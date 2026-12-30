package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"

	lua "github.com/yuin/gopher-lua"
)

const (
	syncConfigVersion   uint16 = 2
	replayFormatVersion uint16 = 3
	replayMagic                = "IKRPLCFG"
	replaySyncMagic            = "IKRPLSYN"
)

type SyncScope string

const (
	syncStrict SyncScope = "strict"
	syncHost   SyncScope = "host"
)

type SyncSetting struct {
	Path  string `json:"path"`
	Value string `json:"value"`
}

type SyncHandshake struct {
	SyncVersion        uint16        `json:"sync_version"`
	Strict             []SyncSetting `json:"strict,omitempty"`
	Host               []SyncSetting `json:"host,omitempty"`
	ContentFingerprint string        `json:"content_fingerprint,omitempty"`
}

type ReplayHeader struct {
	FormatVersion      uint16        `json:"format_version"`
	SyncVersion        uint16        `json:"sync_version"`
	Strict             []SyncSetting `json:"strict,omitempty"`
	Host               []SyncSetting `json:"host,omitempty"`
	ContentFingerprint string        `json:"content_fingerprint,omitempty"`
	Room               bool          `json:"room,omitempty"`
}

type SessionConfigOverride struct {
	Active             bool
	Source             string
	Strict             []SyncSetting
	OriginalHost       []SyncSetting
	AppliedHost        []SyncSetting
	SyncVersion        uint16
	ContentFingerprint string
}

// -----------------------------------------------------------------------------
// Replay file handling
// -----------------------------------------------------------------------------

func writeReplayHeader(w io.Writer, header *ReplayHeader) error {
	if header == nil {
		return nil
	}
	body, err := json.Marshal(header)
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(replayMagic)); err != nil {
		return err
	}
	if err := binary.Write(w, binary.LittleEndian, uint16(replayFormatVersion)); err != nil {
		return err
	}
	if err := binary.Write(w, binary.LittleEndian, uint32(len(body))); err != nil {
		return err
	}
	_, err = w.Write(body)
	return err
}

func readReplayHeader(f *os.File) (*ReplayHeader, error) {
	if f == nil {
		return nil, nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	magic := make([]byte, len(replayMagic))
	if _, err := io.ReadFull(f, magic); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, fmt.Errorf("missing replay header")
		}
		return nil, err
	}
	if string(magic) != replayMagic {
		return nil, fmt.Errorf("invalid replay header magic")
	}

	var version uint16
	if err := binary.Read(f, binary.LittleEndian, &version); err != nil {
		return nil, err
	}
	if version != replayFormatVersion {
		return nil, fmt.Errorf("unsupported replay format version: %d", version)
	}
	var size uint32
	if err := binary.Read(f, binary.LittleEndian, &size); err != nil {
		return nil, err
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(f, body); err != nil {
		return nil, err
	}

	var header ReplayHeader
	if err := json.Unmarshal(body, &header); err != nil {
		return nil, err
	}
	header.FormatVersion = version
	return &header, nil
}

// -----------------------------------------------------------------------------
// Deterministic config helpers
// -----------------------------------------------------------------------------

func cloneSyncSettings(in []SyncSetting) []SyncSetting {
	out := make([]SyncSetting, len(in))
	copy(out, in)
	return out
}

func formatSyncValue(v reflect.Value) (string, error) {
	for v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return "", nil
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			return "1", nil
		}
		return "0", nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64), nil
	case reflect.String:
		return v.String(), nil
	case reflect.Slice, reflect.Array:
		parts := make([]string, 0, v.Len())
		for i := 0; i < v.Len(); i++ {
			s, err := formatSyncValue(v.Index(i))
			if err != nil {
				return "", err
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, ", "), nil
	default:
		return "", fmt.Errorf("unsupported sync value kind: %s", v.Kind())
	}
}

func collectSyncSettings(cfg *Config, scope SyncScope) ([]SyncSetting, error) {
	out := make([]SyncSetting, 0, 64)

	var walk func(v reflect.Value, path []string) error
	walk = func(v reflect.Value, path []string) error {
		for v.Kind() == reflect.Ptr {
			if v.IsNil() {
				return nil
			}
			v = v.Elem()
		}
		if !v.IsValid() || v.Kind() != reflect.Struct {
			return nil
		}

		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			if sf.PkgPath != "" {
				continue
			}

			iniTag := sf.Tag.Get("ini")
			syncTag := sf.Tag.Get("sync")
			fv := v.Field(i)

			if strings.HasPrefix(strings.ToLower(iniTag), "map:") {
				if syncTag != string(scope) {
					continue
				}
				if fv.Kind() != reflect.Map || fv.IsNil() {
					continue
				}
				keys := fv.MapKeys()
				sort.Slice(keys, func(i, j int) bool {
					return strings.ToLower(keys[i].String()) < strings.ToLower(keys[j].String())
				})
				for _, mk := range keys {
					mv := fv.MapIndex(mk)
					s, err := formatSyncValue(mv)
					if err != nil {
						return fmt.Errorf("%s: %w", strings.Join(append(path, mk.String()), "."), err)
					}
					out = append(out, SyncSetting{
						Path:  strings.Join(append(path, mk.String()), "."),
						Value: s,
					})
				}
				continue
			}

			if iniTag == "" {
				if fv.Kind() == reflect.Struct || (fv.Kind() == reflect.Ptr && fv.Type().Elem().Kind() == reflect.Struct) {
					if err := walk(fv, path); err != nil {
						return err
					}
				}
				continue
			}

			nextPath := append(path, iniTag)
			if syncTag == string(scope) {
				s, err := formatSyncValue(fv)
				if err != nil {
					return fmt.Errorf("%s: %w", strings.Join(nextPath, "."), err)
				}
				out = append(out, SyncSetting{
					Path:  strings.Join(nextPath, "."),
					Value: s,
				})
				continue
			}

			if fv.Kind() == reflect.Struct || (fv.Kind() == reflect.Ptr && fv.Type().Elem().Kind() == reflect.Struct) {
				if err := walk(fv, nextPath); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if err := walk(reflect.ValueOf(cfg).Elem(), nil); err != nil {
		return nil, err
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func settingsToMap(in []SyncSetting) map[string]string {
	out := make(map[string]string, len(in))
	for _, s := range in {
		out[s.Path] = s.Value
	}
	return out
}

func verifySyncSettings(expected, actual []SyncSetting) []string {
	exp := settingsToMap(expected)
	got := settingsToMap(actual)
	out := make([]string, 0, 8)

	for path, ev := range exp {
		gv, ok := got[path]
		if !ok {
			out = append(out, fmt.Sprintf("%s missing (expected=%s)", path, ev))
			continue
		}
		if gv != ev {
			out = append(out, fmt.Sprintf("%s mismatch (expected=%s actual=%s)", path, ev, gv))
		}
	}
	for path, gv := range got {
		if _, ok := exp[path]; !ok {
			out = append(out, fmt.Sprintf("%s unexpected (actual=%s)", path, gv))
		}
	}

	sort.Strings(out)
	return out
}

func logSyncVerification(prefix string, expected, actual []SyncSetting) {
	issues := verifySyncSettings(expected, actual)
	if len(issues) == 0 {
		log.Printf("%s: OK (%d settings)", prefix, len(expected))
		return
	}
	log.Printf("%s: %d issue(s)", prefix, len(issues))
	for _, issue := range issues {
		log.Printf("%s: %s", prefix, issue)
	}
}

func normalizeRatioKey(w, h int64) string {
	if w == 0 || h == 0 {
		return "invalid"
	}
	if w < 0 {
		w = -w
	}
	if h < 0 {
		h = -h
	}
	gcd := func(a, b int64) int64 {
		for b != 0 {
			a, b = b, a%b
		}
		if a == 0 {
			return 1
		}
		return a
	}
	g := gcd(w, h)
	return fmt.Sprintf("%d:%d", w/g, h/g)
}

func effectiveFightAspectKey(m map[string]string) (string, error) {
	parse := func(path string) (int64, error) {
		v, ok := m[path]
		if !ok {
			return 0, fmt.Errorf("missing %s", path)
		}
		return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	}

	fw, err := parse("Video.FightAspectWidth")
	if err != nil {
		return "", err
	}
	fh, err := parse("Video.FightAspectHeight")
	if err != nil {
		return "", err
	}

	switch {
	case fw == -1 && fh == -1:
		return "stage", nil
	case fw == 0 && fh == 0:
		gw, err := parse("Video.GameWidth")
		if err != nil {
			return "", err
		}
		gh, err := parse("Video.GameHeight")
		if err != nil {
			return "", err
		}
		return "resolution:" + normalizeRatioKey(gw, gh), nil
	default:
		return "custom:" + normalizeRatioKey(fw, fh), nil
	}
}

func validateStrictCompatibility(local, remote []SyncSetting, replayMode bool) error {
	localMap := settingsToMap(local)
	remoteMap := settingsToMap(remote)

	ignoreDirect := map[string]bool{
		"Video.GameWidth":         true,
		"Video.GameHeight":        true,
		"Video.FightAspectWidth":  true,
		"Video.FightAspectHeight": true,
	}

	paths := settingsToMap(local)
	for path := range remoteMap {
		paths[path] = ""
	}
	for path := range paths {
		if ignoreDirect[path] {
			continue
		}
		lv, known := localMap[path]
		rv, sent := remoteMap[path]
		if !sent && replayMode {
			continue
		}
		if known != sent || lv != rv {
			sys.sessionWarning = fmt.Sprintf(
				sys.motif.WarningInfo.Text.Text["config"],
				fmt.Sprintf("%s (local=%s remote=%s)", path, lv, rv),
			)
			return Error(sys.sessionWarning)
		}
	}

	la, lerr := effectiveFightAspectKey(localMap)
	ra, rerr := effectiveFightAspectKey(remoteMap)
	if lerr == nil && rerr == nil && la != ra {
		sys.sessionWarning = fmt.Sprintf(sys.motif.WarningInfo.Text.Text["config"], fmt.Sprintf("effective fight aspect differs (local=%s remote=%s)", la, ra))
		return Error(sys.sessionWarning)
	}

	return nil
}

func validateHostSignature(local, remote []SyncSetting) error {
	localMap := settingsToMap(local)
	remoteMap := settingsToMap(remote)
	if len(localMap) != len(remoteMap) {
		return Error("Sync host config schema mismatch")
	}
	for path := range localMap {
		if _, ok := remoteMap[path]; !ok {
			return Error("Sync host config schema mismatch")
		}
	}
	return nil
}

func applySyncSettings(cfg *Config, settings []SyncSetting, strict bool) error {
	shared, err := collectSyncSettings(cfg, syncHost)
	if err != nil {
		return err
	}
	allowed := settingsToMap(shared)
	for _, s := range settings {
		if _, ok := allowed[s.Path]; !ok {
			log.Printf("Ignoring sync setting %s, it is not shared", s.Path)
			continue
		}
		if err := SetValue(cfg, s.Path, s.Value); err != nil {
			if strict {
				return fmt.Errorf("%s: %w", s.Path, err)
			}
			log.Printf("Ignoring sync setting %s during best-effort apply: %v", s.Path, err)
		}
	}
	cfg.normalize()
	sys.onSyncConfigChanged()
	return nil
}

func validateContentFingerprint(local, remote string) error {
	if local != "" && remote != "" && local != remote {
		return Error("Content/build mismatch between peers")
	}
	return nil
}

// -----------------------------------------------------------------------------
// System deterministic/session lifecycle
// -----------------------------------------------------------------------------

func (s *System) onSyncConfigChanged() {
}

func (s *System) currentContentFingerprint() string {
	// TODO: replace with real content/build fingerprint handshake.
	return ""
}

func (s *System) beginSessionOverride(source string, strict, host []SyncSetting, contentFingerprint string) error {
	if s.netplayOverride.Active {
		return nil
	}
	originalHost, err := collectSyncSettings(&s.cfg, syncHost)
	if err != nil {
		return err
	}
	if err := applySyncSettings(&s.cfg, host, source == "netplay"); err != nil {
		return err
	}
	appliedHost, err := collectSyncSettings(&s.cfg, syncHost)
	if err != nil {
		return err
	}
	s.netplayOverride = SessionConfigOverride{
		Active:             true,
		Source:             source,
		Strict:             cloneSyncSettings(strict),
		OriginalHost:       originalHost,
		AppliedHost:        cloneSyncSettings(host),
		SyncVersion:        syncConfigVersion,
		ContentFingerprint: contentFingerprint,
	}
	log.Printf("%s sync config override started: strict=%d host=%d fingerprint=%q",
		strings.Title(source), len(strict), len(host), contentFingerprint)
	logSyncVerification(strings.Title(source)+" host override verification", host, appliedHost)
	return nil
}

func (s *System) endSyncSessionOverride() error {
	if !s.netplayOverride.Active {
		return nil
	}
	source := s.netplayOverride.Source
	expected := cloneSyncSettings(s.netplayOverride.OriginalHost)
	if err := applySyncSettings(&s.cfg, s.netplayOverride.OriginalHost, false); err != nil {
		return err
	}
	restoredHost, err := collectSyncSettings(&s.cfg, syncHost)
	if err != nil {
		return err
	}
	logSyncVerification(strings.Title(source)+" host restore verification", expected, restoredHost)
	s.netplayOverride = SessionConfigOverride{}
	return nil
}

func (s *System) currentReplayHeader() *ReplayHeader {
	if !s.netplayOverride.Active {
		return nil
	}
	return &ReplayHeader{
		FormatVersion:      replayFormatVersion,
		SyncVersion:        s.netplayOverride.SyncVersion,
		Strict:             cloneSyncSettings(s.netplayOverride.Strict),
		Host:               cloneSyncSettings(s.netplayOverride.AppliedHost),
		ContentFingerprint: s.netplayOverride.ContentFingerprint,
	}
}

func (s *System) popSessionWarning() string {
	text := s.sessionWarning
	s.sessionWarning = ""
	return text
}

func (s *System) synchronizeNetplayConfig(nc *NetConnection) (*ReplayHeader, error) {
	if s.netplayOverride.Active {
		return s.currentReplayHeader(), nil
	}

	localStrict, err := collectSyncSettings(&s.cfg, syncStrict)
	if err != nil {
		return nil, err
	}
	localHost, err := collectSyncSettings(&s.cfg, syncHost)
	if err != nil {
		return nil, err
	}
	localFingerprint := s.currentContentFingerprint()

	if nc.host {
		hostPayload := SyncHandshake{
			SyncVersion:        syncConfigVersion,
			Strict:             localStrict,
			Host:               localHost,
			ContentFingerprint: localFingerprint,
		}
		log.Printf("Netplay sync config host->peer: sending strict=%d host=%d fingerprint=%q",
			len(localStrict), len(localHost), localFingerprint)
		if err := nc.send(nc.remote, netMessage{Kind: msgConfig, Handshake: &hostPayload}); err != nil {
			return nil, err
		}

		reply, err := nc.receive(msgConfig)
		if err != nil {
			return nil, err
		}
		if reply.Handshake == nil {
			return nil, Error("Synchronization error")
		}
		guestPayload := *reply.Handshake
		log.Printf("Netplay sync config peer->host ack: strict=%d host=%d fingerprint=%q",
			len(guestPayload.Strict), len(guestPayload.Host), guestPayload.ContentFingerprint)
		if guestPayload.SyncVersion != syncConfigVersion {
			return nil, Error("Sync config version mismatch")
		}
		if err := validateHostSignature(localHost, guestPayload.Host); err != nil {
			return nil, err
		}
		if err := validateStrictCompatibility(localStrict, guestPayload.Strict, false); err != nil {
			return nil, err
		}
		if err := validateContentFingerprint(localFingerprint, guestPayload.ContentFingerprint); err != nil {
			return nil, err
		}
		if err := s.beginSessionOverride("netplay", localStrict, localHost, localFingerprint); err != nil {
			return nil, err
		}
		return s.currentReplayHeader(), nil
	}

	message, err := nc.receive(msgConfig)
	if err != nil {
		return nil, err
	}
	if message.Handshake == nil {
		return nil, Error("Synchronization error")
	}
	hostPayload := *message.Handshake
	log.Printf("Netplay sync config host->peer received: strict=%d host=%d fingerprint=%q",
		len(hostPayload.Strict), len(hostPayload.Host), hostPayload.ContentFingerprint)

	guestPayload := SyncHandshake{
		SyncVersion:        syncConfigVersion,
		Strict:             localStrict,
		Host:               localHost,
		ContentFingerprint: localFingerprint,
	}
	sendGuestPayload := func() error {
		log.Printf("Netplay sync config peer->host ack: sending strict=%d host=%d fingerprint=%q",
			len(guestPayload.Strict), len(guestPayload.Host), localFingerprint)
		return nc.send(nc.remote, netMessage{Kind: msgConfig, Handshake: &guestPayload})
	}

	if hostPayload.SyncVersion != syncConfigVersion {
		if err := sendGuestPayload(); err != nil {
			return nil, err
		}
		return nil, Error("Sync config version mismatch")
	}
	if err := validateHostSignature(localHost, hostPayload.Host); err != nil {
		if werr := sendGuestPayload(); werr != nil {
			return nil, werr
		}
		return nil, err
	}
	if err := validateStrictCompatibility(localStrict, hostPayload.Strict, false); err != nil {
		if werr := sendGuestPayload(); werr != nil {
			return nil, werr
		}
		return nil, err
	}
	if err := validateContentFingerprint(localFingerprint, hostPayload.ContentFingerprint); err != nil {
		if werr := sendGuestPayload(); werr != nil {
			return nil, werr
		}
		return nil, err
	}
	if err := s.beginSessionOverride("netplay", hostPayload.Strict, hostPayload.Host, hostPayload.ContentFingerprint); err != nil {
		return nil, err
	}

	if err := sendGuestPayload(); err != nil {
		return nil, err
	}

	return s.currentReplayHeader(), nil
}

func (s *System) beginReplaySession(rf *ReplayFile) error {
	if rf == nil {
		return nil
	}
	log.Printf("Replay sync header loaded: strict=%d host=%d fingerprint=%q",
		len(rf.strictSettings), len(rf.hostSettings), rf.contentFingerprint)
	if len(rf.hostSettings) == 0 && len(rf.strictSettings) == 0 {
		log.Printf("Replay sync config: no header settings to apply")
		return nil
	}

	localStrict, err := collectSyncSettings(&s.cfg, syncStrict)
	if err != nil {
		return err
	}
	if err := validateStrictCompatibility(localStrict, rf.strictSettings, true); err != nil {
		log.Printf("Replay strict compatibility check failed: %v", err)
		return err
	}
	log.Printf("Replay strict compatibility check: OK")
	return s.beginSessionOverride("replay", rf.strictSettings, rf.hostSettings, rf.contentFingerprint)
}

func roomGame() string {
	hash := fnv.New64a()
	if text, err := LoadText(sys.motif.Files.Select); err == nil {
		hash.Write([]byte(strings.ReplaceAll(text, "\r\n", "\n")))
	}
	return fmt.Sprintf("%s-%x", Version, hash.Sum64())
}

func steamIDString(id uint64) lua.LString {
	if id == 0 {
		return ""
	}
	return lua.LString(strconv.FormatUint(id, 10))
}

func errorString(err error) lua.LString {
	if err == nil {
		return ""
	}
	return lua.LString(err.Error())
}
