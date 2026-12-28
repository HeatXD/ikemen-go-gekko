package main

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"log"
	"math"
	"math/rand"
	"os"
	"strings"
	"time"

	"github.com/ikemen-engine/Ikemen-GO/gekko"
	"github.com/ikemen-engine/Ikemen-GO/netlink"
)

const (
	maxPredictionWindow = 16
	maxRunahead         = 8
	maxFrameDelay       = 30
	maxSpectators       = 16
	maxSpectatorDelay   = 600
	rewindInterval      = 120
	replaySeekFrames    = 300
	noFrame             = math.MaxInt32
	dilationPerFrame    = 0.01
	maxDilation         = 0.03
	framesAheadDeadZone = 0.5
	rollbackLogEntries  = 90
	catchUpBudget       = 12 * time.Millisecond
	fuzzHoldFrames      = 12
	statsVisible        = 2 * time.Second
	statsInterval       = 250 * time.Millisecond
)

var replaySpeeds = []float32{-4, -2, -1, -0.5, -0.25, 0.25, 0.5, 1, 2, 4, 8}

type RollbackProperties struct {
	FrameDelay        int  `ini:"FrameDelay"`
	PredictionWindow  int  `ini:"PredictionWindow" sync:"host"`
	Runahead          int  `ini:"Runahead"`
	LimitedSaving     bool `ini:"LimitedSaving"`
	DesyncDetection   bool `ini:"DesyncDetection" sync:"host"`
	DisconnectTimeout int  `ini:"DisconnectTimeout" sync:"host"`
	StateLogsEnabled  bool `ini:"StateLogsEnabled"`
	GekkoLogsEnabled  bool `ini:"GekkoLogsEnabled"`
	SaveStageData     bool `ini:"SaveStageData" sync:"host"`
	DesyncTest        bool `ini:"DesyncTest" sync:"host"`
	DesyncTestFrames  int  `ini:"DesyncTestFrames"`
	DesyncTestAI      bool `ini:"DesyncTestAI"`
}

type RollbackSystem struct {
	session       *RollbackSession
	netConnection *NetConnection
	inputs        netFrame
	motif         *Motif
	free          []*GameState
}

type savedState struct {
	frame int
	state *GameState
}

type RollbackSession struct {
	config       RollbackProperties
	game         *gekko.Session
	nc           *NetConnection
	replay       *ReplayFile
	readers      [netPlayers]*InputReader
	fuzz         *rand.Rand
	fuzzInputs   netFrame
	states       map[int]*savedState
	slots        int
	saves        bool
	endFrame     int
	lastFrame    int
	inRollback   bool
	rewinding    bool
	framesAhead  float32
	dilation     float64
	speed        float32
	paused       bool
	replayDesync bool
	statsUntil   time.Time
	cached       matchStats
	cachedAt     time.Time
	log          RollbackLogger
}

func (rs *RollbackSystem) hijackRunMatch() bool {
	if err := rs.start(); err != nil {
		if rs.netConnection != nil {
			rs.netConnection.fail(err)
		} else {
			LogMessage("Cannot start the match session: %v", err)
			sys.esc = true
		}
		rs.finish()
		return false
	}
	for rs.session.advance() {
		sys.tickSound()
		sys.cueDraw()
		sys.renderFrame()
		if !sys.update() {
			break
		}
		if sys.esc {
			rs.session.abort()
			break
		}
		if rs.playback() != nil {
			sys.runShortcuts()
		}
	}
	rs.finish()
	return false
}

func (rs *RollbackSystem) start() (err error) {
	r := &RollbackSession{
		config:    sys.cfg.Netplay.Rollback,
		states:    make(map[int]*savedState),
		endFrame:  noFrame,
		lastFrame: -1,
		speed:     1,
		log:       NewRollbackLogger(time.Now().Format("2006-01-02_15-04-05")),
	}
	window := Clamp(r.config.PredictionWindow, 0, maxPredictionWindow)
	runahead := Clamp(r.config.Runahead, 0, maxRunahead)
	rs.session = r
	sys.motif.modified = false
	motif := sys.motif
	rs.motif = &motif
	rs.inputs = netFrame{}
	logFile := ""
	if r.config.GekkoLogsEnabled {
		logFile = "save/logs/GekkoNet.log"
	}
	gekko.SetLogFile(logFile)
	sys.matchTime = 0

	switch {
	case sys.replayFile != nil:
		r.replay = sys.replayFile
		if r.replay.closed || sys.esc {
			return Error("the replay ended")
		}
		if r.replay.watch != nil {
			return nil
		}
		if r.game, err = gekko.NewReplaySession(r.replay.current.recording); err != nil {
			return err
		}
		r.saves = true
		r.game.EnableRewind(0, rewindInterval)
	case sys.netConnection != nil:
		rs.netConnection = sys.netConnection
		sys.netConnection = nil
		r.nc = rs.netConnection
		sys.preMatchTime = r.nc.preMatchTime
		if r.nc.closed || sys.esc || sys.gameEnd {
			return Error("Netplay session cancelled")
		}
		r.slots = window + maxRunahead + 4
		r.saves = window > 0 || runahead > 0
		cfg := gameSessionConfig(window, r.config.LimitedSaving, r.config.DesyncDetection)
		if err = r.nc.openSession(cfg, Max(0, r.config.FrameDelay)); err != nil {
			return err
		}
		r.game = r.nc.session.Session
		r.game.SetRunahead(runahead)
	default:
		distance := Clamp(r.config.DesyncTestFrames, 1, maxPredictionWindow)
		r.slots = distance + 4
		r.saves = true
		cfg := gameSessionConfig(distance, false, true)
		cfg.CheckDistance = distance
		if r.game, err = gekko.NewStressSession(cfg); err != nil {
			return err
		}
		for player := range r.readers {
			r.readers[player] = NewInputReader()
			r.game.AddLocalPlayer()
		}
		r.fuzz = rand.New(rand.NewSource(int64(sys.randseed)))
	}
	return nil
}

func (rs *RollbackSystem) finish() {
	r := rs.session
	if r.nc != nil {
		r.nc.confirmed = r.lastFrame - Clamp(r.config.PredictionWindow, 0, maxPredictionWindow) - 1
		if !r.nc.closed {
			r.nc.closeSession()
		}
	} else if r.game != nil {
		r.game.Close()
	}
	rs.motif, rs.free = nil, nil
	sys.dropStaleSounds()
	sys.netConnection = rs.netConnection
	rs.netConnection = nil
	rs.session = nil
}

func (rs *RollbackSystem) frameDuration() time.Duration {
	return time.Duration(float64(time.Second) / rs.session.tickRate())
}

func (r *RollbackSession) tickRate() float64 {
	return 60 * (1 - r.dilation)
}

func (r *RollbackSession) dilateTime() {
	r.framesAhead = r.game.FramesAhead()
	ahead := float64(r.framesAhead)
	if math.Abs(ahead) < framesAheadDeadZone {
		r.dilation = 0
		return
	}
	r.dilation = math.Max(-maxDilation, math.Min(ahead*dilationPerFrame, maxDilation))
}

func (r *RollbackSession) abort() {
	if r.nc != nil {
		r.nc.confirmed = r.lastFrame - Clamp(r.config.PredictionWindow, 0, maxPredictionWindow) - 1
		r.nc.Close()
	} else if r.replay != nil {
		r.replay.finish()
	}
}

func (r *RollbackSession) advance() bool {
	defer sys.dropStaleSounds()
	switch {
	case r.nc != nil:
		return r.advanceNetplay()
	case r.replay != nil && r.replay.watch != nil:
		return r.advanceWatch()
	case r.replay != nil:
		return r.advanceReplay()
	}
	return r.advanceStress()
}

func (r *RollbackSession) ended() bool {
	if r.endFrame == noFrame {
		return false
	}
	if sys.endMatch {
		sys.esc = true
	}
	return true
}

func (r *RollbackSession) advanceNetplay() bool {
	r.dilateTime()
	input := readLocalInput(r.nc.reader, 0)
	r.game.AddLocalInput(r.nc.localPlayer(), input.encode())
	if !r.nc.started && time.Since(r.nc.opened) >= time.Duration(sys.cfg.Netplay.SyncTimeout)*time.Millisecond {
		r.nc.fail(Error("Timed out waiting for the other player"))
		return false
	}
	for _, event := range r.nc.session.update(r) {
		switch event.Type {
		case gekko.SessionStarted:
			r.nc.started = true
		case gekko.PlayerDisconnected:
			if event.Handle < netPlayers {
				return r.stopNetplay(r.nc.disconnectError(event.Handle))
			}
		case gekko.DesyncDetected:
			log.Printf("Rollback desync detected: frame=%d local=%08x remote=%08x", event.Frame, event.LocalChecksum, event.RemoteChecksum)
			return r.stopNetplay(Error(sys.motif.WarningInfo.Text.Text["desync"]))
		}
	}
	if !r.nc.link.Connected() {
		return r.stopNetplay(r.nc.disconnectError(1 - r.nc.localPlayer()))
	}
	window := Clamp(r.config.PredictionWindow, 0, maxPredictionWindow)
	r.nc.confirmed = r.lastFrame - window - 1
	r.nc.service()
	if r.nc.confirmed >= r.endFrame {
		return !r.ended()
	}
	return true
}

func (r *RollbackSession) stopNetplay(err error) bool {
	if r.config.StateLogsEnabled {
		r.log.saveStateLogs()
	}
	r.nc.confirmed = r.lastFrame - Clamp(r.config.PredictionWindow, 0, maxPredictionWindow) - 1
	r.nc.fail(err)
	return false
}

func (r *RollbackSession) advanceWatch() bool {
	started := time.Now()
	for {
		frame, ok := r.replay.next()
		if !ok {
			break
		}
		r.simulate(r.lastFrame+1, frame)
		if r.ended() {
			return false
		}
		if !r.replay.catchingUp() || time.Since(started) >= catchUpBudget {
			return true
		}
	}
	if r.replay.watch.left() {
		r.replay.watch.warn()
		r.replay.finish()
		return false
	}
	if r.replay.ended() {
		sys.esc = true
		return false
	}
	return true
}

func (r *RollbackSession) advanceReplay() bool {
	r.game.Update(r)
	for _, event := range r.game.Events() {
		switch event.Type {
		case gekko.ReplayDesync:
			r.replayDesync = true
			log.Printf("Replay desync: frame=%d checksum=%08x recorded=%08x", event.Frame, event.LocalChecksum, event.RemoteChecksum)
		case gekko.ReplayFinished:
			if r.endFrame == noFrame {
				r.replay.finish()
				return false
			}
		}
	}
	return !r.ended()
}

func (r *RollbackSession) advanceStress() bool {
	for player := range r.readers {
		input := readLocalInput(r.readers[player], player)
		if r.config.DesyncTestAI {
			if r.fuzz.Intn(fuzzHoldFrames) == 0 {
				r.fuzzInputs[player].bits = InputBits(r.fuzz.Intn(1<<14) & r.fuzz.Intn(1<<14))
			}
			input = r.fuzzInputs[player]
		}
		r.game.AddLocalInput(player, input.encode())
	}
	r.game.Update(r)
	for _, event := range r.game.Events() {
		if event.Type == gekko.DesyncDetected {
			LogMessage("Stress test desync: frame=%d checksum=%08x resimulated=%08x", event.Frame, event.LocalChecksum, event.RemoteChecksum)
			if r.config.StateLogsEnabled {
				r.log.saveStateLogs()
			}
			sys.sessionWarning = sys.motif.WarningInfo.Text.Text["desync"]
			sys.esc = true
			return false
		}
	}
	return !(r.lastFrame > r.endFrame+r.slots && r.ended())
}

func (r *RollbackSession) Advance(frame int, inputs []byte, rollingBack, runningAhead bool) {
	decoded := decodeNetFrame(inputs)
	if r.nc != nil && !runningAhead {
		r.nc.segment().record(frame, decoded)
	}
	r.inRollback = rollingBack
	r.rewinding = rollingBack
	if runningAhead {
		last := r.lastFrame
		r.simulate(frame, decoded)
		r.lastFrame = last
	} else {
		r.simulate(frame, decoded)
	}
	r.inRollback = false
}

func (r *RollbackSession) simulate(frame int, inputs netFrame) {
	r.lastFrame = frame
	if frame > r.endFrame {
		return
	}
	sys.rollback.inputs = inputs
	if !sys.rollback.simulateFrame() {
		r.endFrame = frame
	}
}

func (r *RollbackSession) stateID(frame int) int {
	if r.replay != nil {
		return frame + 1
	}
	return (frame + 1) % r.slots
}

func (r *RollbackSession) Save(frame int) uint32 {
	if !r.saves {
		return liveChecksum()
	}
	if r.replay != nil && (frame+1)%rewindInterval != 0 {
		if !r.rewinding {
			return liveChecksum()
		}
		r.dropRewindStates((frame + 1) / rewindInterval)
	}
	saved := r.saveSlot(r.stateID(frame), frame)
	if r.config.StateLogsEnabled {
		r.log.logState("Saving", r.stateID(frame), saved.state)
		r.log.updateStateLogs()
	}
	if r.config.DesyncTest && r.replay == nil {
		return uint32(saved.state.Checksum())
	}
	return liveChecksum()
}

func (r *RollbackSession) saveSlot(id, frame int) *savedState {
	r.freeState(id)
	saved := &savedState{frame: frame}
	if free := sys.rollback.free; len(free) > 0 {
		saved.state, sys.rollback.free = free[len(free)-1], free[:len(free)-1]
	} else {
		saved.state = NewGameState()
	}
	r.states[id] = saved
	saved.state.SaveState()
	return saved
}

func (r *RollbackSession) loadSlot(saved *savedState) {
	saved.state.LoadState()
}

func (r *RollbackSession) dropRewindStates(block int) {
	for id := range r.states {
		if id%rewindInterval != 0 && id/rewindInterval != block {
			r.freeState(id)
		}
	}
}

func (r *RollbackSession) Load(frame int) {
	saved := r.states[r.stateID(frame)]
	if saved == nil || saved.frame != frame {
		panic(fmt.Sprintf("no saved state for frame %d", frame))
	}
	r.loadSlot(saved)
	r.lastFrame = frame
	if frame < r.endFrame {
		r.endFrame = noFrame
	}
	if r.config.StateLogsEnabled {
		r.log.logState("Loading", frame, saved.state)
	}
}

func (r *RollbackSession) LoadRemote(int) {}

func (r *RollbackSession) freeState(id int) {
	saved := r.states[id]
	if saved == nil {
		return
	}
	sys.rollback.free = append(sys.rollback.free, saved.state)
	delete(r.states, id)
}

func (rs *RollbackSystem) simulateFrame() bool {
	for {
		sys.frameStepFlag = false
		if !sys.runNextRound() {
			return false
		}
		sys.action()
		sys.uiAction()
		if sys.addFrameTime(sys.turbo) {
			break
		}
	}
	return !(sys.fightLoopEnd && !sys.postMatchFlg) && !sys.endMatch
}

func (rs *RollbackSystem) playback() *RollbackSession {
	if r := rs.session; r != nil && r.replay != nil && r.replay.watch == nil && r.game != nil {
		return r
	}
	return nil
}

func (r *RollbackSession) playbackSpeed() float32 {
	if r.paused {
		return 0
	}
	return r.speed
}

func (r *RollbackSession) setSpeed(speed float32) {
	r.speed = speed
	r.paused = speed == 0
	r.game.SetPlaybackSpeed(speed)
}

func (r *RollbackSession) setPaused(paused bool) {
	r.paused = paused
	if r.speed == 0 {
		r.speed = 1
	}
	r.game.SetPlaybackSpeed(r.playbackSpeed())
}

func (r *RollbackSession) changeSpeed(step int) {
	index := 0
	for i, speed := range replaySpeeds {
		if speed <= r.speed {
			index = i
		}
	}
	r.setSpeed(replaySpeeds[Clamp(index+step, 0, len(replaySpeeds)-1)])
}

func (r *RollbackSession) skip(frames int) {
	if frame, first, last, ok := r.game.PlaybackPosition(); ok {
		r.game.Seek(Clamp(frame+frames, first, last))
	}
}

func (rs *RollbackSystem) playbackKey(key Key) bool {
	r := rs.playback()
	if r == nil {
		return false
	}
	switch key {
	case StringToKeyLUT["SPACE"], StringToKeyLUT["PAUSE"]:
		r.setPaused(!r.paused)
	case StringToKeyLUT["LEFT"]:
		r.skip(-replaySeekFrames)
	case StringToKeyLUT["RIGHT"]:
		r.skip(replaySeekFrames)
	case StringToKeyLUT["UP"]:
		r.changeSpeed(1)
	case StringToKeyLUT["DOWN"]:
		r.changeSpeed(-1)
	case StringToKeyLUT["COMMA"]:
		r.setPaused(true)
		r.skip(-1)
	case StringToKeyLUT["PERIOD"], StringToKeyLUT["SCROLLLOCK"]:
		r.setPaused(true)
		r.skip(1)
	default:
		return false
	}
	r.statsUntil = time.Now().Add(statsVisible)
	return true
}

type RollbackLogger struct {
	filename   string
	currentLog strings.Builder
	logs       [rollbackLogEntries]string
}

func NewRollbackLogger(timestamp string) RollbackLogger {
	gl := RollbackLogger{filename: "save/logs/Rollback-State-" + timestamp + ".log"}
	return gl
}

func (g *RollbackLogger) logState(action string, stateIdx int, state *GameState) {
	//fmt.Fprintf(&g.currentLog, "State Logger: \n")
	fmt.Fprintf(&g.currentLog, "%s data for the state in slot %d\n", action, stateIdx)

	if state.isSpeculativeFrame {
		fmt.Fprintf(&g.currentLog, "Frame type: Speculative\n")
	} else {
		fmt.Fprintf(&g.currentLog, "Frame type: Confirmed\n")
	}

	fmt.Fprintf(&g.currentLog, "Checksum: %d\n", state.Checksum()) // Calls String() again. Minor issue
	fmt.Fprintf(&g.currentLog, "%s\n", state.String())
}

func (g *RollbackLogger) logRoundSkipCheck(fadeoutStart int32, anyButton, roundnotskip, skipEligible, matchEndDialogue bool) {
	if sys.rollback.session == nil || !sys.rollback.session.config.StateLogsEnabled {
		return
	}
	inputs := [netPlayers]InputBits{sys.rollback.inputs[0].bits, sys.rollback.inputs[1].bits}
	fadeoutActive := false
	fadeoutRemain := int32(0)
	if sys.fightScreen.round != nil && sys.fightScreen.round.fadeOut != nil {
		fadeoutActive = sys.fightScreen.round.fadeOut.isActive()
		fadeoutRemain = sys.fightScreen.round.fadeOut.timeRemaining
	}
	fmt.Fprintf(&g.currentLog,
		"RoundSkipCheck MatchTime:%d InRollback:%t RoundState:%d Inputs:[%d/0x%04x %d/0x%04x] "+
			"Intro:%d WinPoseTime:%d WinWaitTime:%d WinSkipped:%t AnyButton:%t "+
			"RoundNotSkip:%t RoundNotOver:%t MatchEndDialogue:%t FadeoutStart:%d "+
			"FadeOutActive:%t FadeOutRemaining:%d SkipEligible:%t\n",
		sys.matchTime, sys.inRollback(), sys.roundState(),
		int16(inputs[0]), uint16(inputs[0]), int16(inputs[1]), uint16(inputs[1]),
		sys.intro, sys.winposetime, sys.winwaittime, sys.winskipped, anyButton,
		roundnotskip, sys.gsf(GSF_roundnotover), matchEndDialogue, fadeoutStart,
		fadeoutActive, fadeoutRemain, skipEligible)
}

func (g *RollbackLogger) logRoundAdvanceCheck(roundOver, tickFrame, motifEndActive, fightLoopEnd, holdPostMatch, canAdvance bool) {
	if sys.rollback.session == nil || !sys.rollback.session.config.StateLogsEnabled {
		return
	}
	fmt.Fprintf(&g.currentLog,
		"RoundAdvanceCheck MatchTime:%d InRollback:%t RoundState:%d Intro:%d "+
			"RoundOver:%t TickFrame:%t MotifEndActive:%t FightLoopEnd:%t "+
			"HoldPostMatch:%t CanAdvance:%t "+
			"TickCount:%d OldTickCount:%d TickCountF:%v NextAddTime:%v "+
			"FrameStep:%t Paused:%t RoundFreeze:%t DialogueActive:%t\n",
		sys.matchTime, sys.inRollback(), sys.roundState(), sys.intro,
		roundOver, tickFrame, motifEndActive, fightLoopEnd, holdPostMatch, canAdvance,
		sys.tickCount, sys.oldTickCount, sys.tickCountF, sys.nextAddTime,
		sys.frameStepFlag, sys.paused, sys.gsf(GSF_roundfreeze),
		sys.motif.di.active)
}

func (g *RollbackLogger) Write(p []byte) (n int, err error) {
	g.currentLog.WriteString(string(p))
	return len(p), nil
}

// Updates state logs using a ring buffer
func (g *RollbackLogger) updateStateLogs() {
	tmp := g.logs
	for i := 0; i < len(g.logs)-1; i++ {
		g.logs[i] = tmp[i+1]
	}
	g.logs[len(g.logs)-1] = g.currentLog.String()
	g.currentLog.Reset()
}

func (g *RollbackLogger) saveStateLogs() {
	// Header indicating the number of entries captured
	// Each save and each load writes one, so this is not quite a frame count
	fullLog := fmt.Sprintf("Writing save state data from the last %d entries.\n\n", len(g.logs))
	// Collect all the logs in the buffer
	for i := range g.logs {
		fullLog += g.logs[i]
	}
	// Save file
	err := os.WriteFile(g.filename, []byte(fullLog), 0666)
	if err != nil {
		fmt.Println(err)
	}
}

func liveChecksum() uint32 {
	// System variables. Check always
	buf := binary.BigEndian.AppendUint32(make([]byte, 0, 512), uint32(sys.randseed))
	buf = binary.BigEndian.AppendUint32(buf, uint32(sys.matchTime))
	buf = binary.BigEndian.AppendUint32(buf, uint32(sys.curRoundTime))
	for i := range sys.scorePoints {
		buf = binary.BigEndian.AppendUint32(buf, math.Float32bits(sys.scorePoints[i]))
		buf = binary.BigEndian.AppendUint32(buf, uint32(sys.comboCount[i]))
	}

	// Round start checks. Ensure both players have the same selection
	if sys.roundState() == 1 {
		// Stage
		stageHash := crc32.ChecksumIEEE([]byte(sys.stage.name))
		buf = binary.BigEndian.AppendUint32(buf, stageHash)

		// Characters
		for i := range sys.chars {
			if len(sys.chars[i]) == 0 {
				continue
			}
			c := sys.chars[i][0]
			nameHash := crc32.ChecksumIEEE([]byte(c.name))
			buf = binary.BigEndian.AppendUint32(buf, nameHash)
		}

		// CharGlobalInfo
		// Checking selected palette is a little overzealous and makes palette modules desync
		//for i := range sys.cgi {
		//	buf = binary.BigEndian.AppendUint32(buf, uint32(sys.cgi[i].palno))
		//}
	}

	// During fight checks
	// Checking life during intros may cause trouble with Turns mode life refill
	if sys.roundState() == 2 || sys.roundState() == 3 {
		// Character data
		for i := range sys.chars {
			if len(sys.chars[i]) == 0 {
				continue
			}
			c := sys.chars[i][0]
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.life))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.redLife))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.dizzyPoints))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.guardPoints))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.power))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.animNo))
			//buf = binary.BigEndian.AppendUint32(buf, math.Float32bits(cc.pos[0])) // These might add float operation errors
			//buf = binary.BigEndian.AppendUint32(buf, math.Float32bits(cc.pos[1]))
			//buf = binary.BigEndian.AppendUint32(buf, math.Float32bits(cc.pos[2]))
		}
	}

	return crc32.ChecksumIEEE(buf)
}

type matchStats struct {
	network     gekko.NetworkStats
	rollback    gekko.RollbackStats
	framesAhead float32
	tickRate    float64
	spectators  int
}

func (rs *RollbackSystem) stats() (matchStats, bool) {
	r := rs.session
	if r == nil || r.nc == nil || r.nc.session == nil {
		return matchStats{}, false
	}
	if time.Since(r.cachedAt) >= statsInterval {
		r.cachedAt = time.Now()
		r.cached = matchStats{
			network:     r.game.NetworkStats(1 - r.nc.localPlayer()),
			rollback:    r.game.RollbackStats(),
			framesAhead: r.framesAhead,
			tickRate:    r.tickRate(),
			spectators:  len(r.nc.link.Peers(netlink.Spectator)),
		}
	}
	return r.cached, true
}

func formatFrames(frame int) string {
	seconds := Max(0, frame) / 60
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

func (rs *RollbackSystem) statusLines() (lines []string) {
	r := rs.session
	if r == nil {
		return nil
	}
	if stats, ok := rs.stats(); ok && sys.cfg.Netplay.ShowStats {
		lines = append(lines,
			fmt.Sprintf("Ping %.0fms  Jitter %.0fms  Up %.1fkB/s  Down %.1fkB/s", stats.network.AvgPing, stats.network.Jitter, stats.network.KBSent, stats.network.KBReceived),
			fmt.Sprintf("Rollback %d  Avg %.1f  Max %d  Ahead %.1f at %.1f Hz  Stalls %d  Spectators %d", stats.rollback.LastFrames, stats.rollback.AvgFrames, stats.rollback.MaxFrames, stats.framesAhead, stats.tickRate, stats.rollback.Stalls, stats.spectators))
	}
	if p := rs.playback(); p != nil && (sys.cfg.Netplay.ShowStats || p.playbackSpeed() != 1 || time.Now().Before(p.statsUntil)) {
		state := fmt.Sprintf("%gx", p.playbackSpeed())
		if p.paused {
			state = "Paused"
		}
		frame, _, last, _ := p.game.PlaybackPosition()
		line := fmt.Sprintf("%s  %s / %s", state, formatFrames(frame), formatFrames(last))
		if p.replayDesync {
			line += "  Desync"
		}
		lines = append(lines, line)
	}
	return lines
}

func (s *System) drawSessionStatus() {
	lines := s.rollback.statusLines()
	if len(lines) == 0 || s.debugFont == nil || s.debugFont.fnt == nil {
		return
	}
	state := s.captureAspectState()
	defer s.restoreAspectState(state)
	panel := aspectStateForSize(s.scrrect[2], s.scrrect[3])
	scaleX, scaleY := s.debugTextScale(panel)
	lineHeight := float32(s.debugFont.fnt.Size[1]) * s.debugFont.yscl / scaleY
	x, y := float32(160), 240-lineHeight*(float32(len(lines))+0.5)
	width := int32(0)
	for _, line := range lines {
		width = Max(width, s.debugFont.fnt.TextWidth(line, 0, 0))
	}
	padding := lineHeight * panel.heightScale / 2
	boxWidth := int32(float32(width)*s.debugFont.xscl*panel.widthScale/scaleX + 2*padding)
	boxHeight := int32(lineHeight*panel.heightScale*float32(len(lines)) + padding)
	FillRect([4]int32{(s.scrrect[2] - boxWidth) / 2, s.scrrect[3] - boxHeight, boxWidth, boxHeight}, 0x000000, [2]int32{255, 0}, nil)
	s.debugFont.SetColor(255, 255, 255, 255)
	for _, line := range lines {
		y += lineHeight
		s.withAspectState(panel, func() {
			s.debugFont.fnt.Print(line, x, y, s.debugFont.xscl/scaleX, s.debugFont.yscl/scaleY, 0,
				Rotation{0, 0, 0}, 0, 0, 0, 0, &s.scrrect, s.debugFont.palfx, s.debugFont.frgba)
		})
	}
}
