package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"hash/crc32"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	contentIDLifetime = time.Minute
	shownDifferences  = 3
	engineContent     = "engine version"
)

var (
	contentExtensions = map[string]bool{
		".def": true, ".cns": true, ".st": true, ".cmd": true, ".air": true, ".zss": true,
		".const": true, ".lua": true, ".zip": true,
	}
	contentTable = crc32.MakeTable(crc32.Castagnoli)
	contentID    string
	contentIDAge time.Time
)

type contentFile struct {
	group, name, path string
	hash              uint32
}

type contentList struct {
	files []*contentFile
	seen  map[string]bool
}

func contentName(path string) string {
	path = filepath.ToSlash(filepath.Clean(path))
	if filepath.IsAbs(path) {
		path = filepath.Base(path)
	}
	return strings.ToLower(path)
}

func (l *contentList) add(group, name, path string) {
	key := group + "\n" + name
	if l.seen[key] {
		return
	}
	l.seen[key] = true
	l.files = append(l.files, &contentFile{group: group, name: name, path: path})
}

func (l *contentList) addFile(group, path string) {
	if zipped, archive, _ := IsZipPath(path); zipped {
		path = archive
	}
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		l.add(group, contentName(path), path)
	}
}

func (l *contentList) addFolder(group, folder string) {
	filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !contentExtensions[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		name, _ := filepath.Rel(folder, path)
		l.add(group, contentName(name), path)
		return nil
	})
}

func (l *contentList) addCharacter(def string) {
	folder := filepath.Dir(def)
	if zipped, archive, _ := IsZipPath(def); zipped {
		l.addFile(contentName(archive), archive)
	} else if base := contentName(folder); base == "chars" || base == "data" || base == "." {
		l.addFile(contentName(def), def)
	} else {
		l.addFolder(base, folder)
	}
}

func listContent() []*contentFile {
	l := &contentList{seen: make(map[string]bool)}
	for i := range sys.sel.charlist {
		if char := &sys.sel.charlist[i]; char.def != "" && !char.personal {
			l.addCharacter(char.def)
		}
	}
	for i := range sys.sel.stagelist {
		stage := &sys.sel.stagelist[i]
		if stage.def != "" {
			l.addFile(contentName(stage.def), stage.def)
		}
		for _, def := range stage.attachedchardef {
			if path := SearchFile(def, []string{stage.def, "", "data/"}, "chars/"); path != "" {
				l.addCharacter(path)
			}
		}
	}
	if sys.motif.Def != "" {
		l.addFolder("data", filepath.Dir(sys.motif.Def))
	}
	l.addFile("data", sys.motif.Files.Select)
	l.addFile("data", sys.fightScreen.def)
	common := &sys.cfg.Common
	for _, group := range []map[string][]string{common.Air, common.Cmd, common.Const, common.States, common.Fx} {
		for _, paths := range group {
			for _, path := range paths {
				l.addFile("data", SearchFile(path, []string{sys.motif.Def, sys.fightScreen.def, "", "data/"}))
			}
		}
	}
	l.addFolder("scripts", "external/script")
	l.addFolder("mods", "external/mods")
	for _, paths := range common.Modules {
		for _, path := range paths {
			l.addFile("mods", path)
		}
	}
	return l.files
}

func hashContent(path string) uint32 {
	if strings.EqualFold(filepath.Ext(path), ".zip") {
		return hashZip(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return hashText(0, data)
}

func hashText(hash uint32, data []byte) uint32 {
	return crc32.Update(hash, contentTable, bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
}

func hashZip(path string) uint32 {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return 0
	}
	defer archive.Close()
	var entries []*zip.File
	for _, entry := range archive.File {
		extension := strings.ToLower(filepath.Ext(entry.Name))
		if contentExtensions[extension] && extension != ".zip" && !entry.FileInfo().IsDir() {
			entries = append(entries, entry)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return contentName(entries[i].Name) < contentName(entries[j].Name) })
	hash := uint32(0)
	for _, entry := range entries {
		data, err := readZipEntry(entry)
		if err != nil {
			return 0
		}
		hash = crc32.Update(hash, contentTable, []byte(contentName(entry.Name)+"\n"))
		hash = hashText(hash, data)
	}
	return hash
}

func readZipEntry(entry *zip.File) ([]byte, error) {
	reader, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

func contentHashes(files []*contentFile) map[string]uint64 {
	var wait sync.WaitGroup
	work := make(chan *contentFile)
	for i := 0; i < Clamp(runtime.NumCPU(), 2, 8); i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for file := range work {
				file.hash = hashContent(file.path)
			}
		}()
	}
	for _, file := range files {
		work <- file
	}
	close(work)
	wait.Wait()

	sort.Slice(files, func(i, j int) bool {
		if files[i].group != files[j].group {
			return files[i].group < files[j].group
		}
		return files[i].name < files[j].name
	})
	hashes := make(map[string]uint64)
	hash := fnv.New64a()
	for i, file := range files {
		fmt.Fprintf(hash, "%s %x\n", file.name, file.hash)
		if i+1 == len(files) || files[i+1].group != file.group {
			hashes[file.group] = hash.Sum64()
			hash.Reset()
		}
	}
	return hashes
}

func currentContent() map[string]uint64 {
	content := contentHashes(listContent())
	version := fnv.New64a()
	version.Write([]byte(Version))
	content[engineContent] = version.Sum64()

	names := make([]string, 0, len(content))
	for name := range content {
		names = append(names, name)
	}
	sort.Strings(names)
	hash := fnv.New64a()
	for _, name := range names {
		fmt.Fprintf(hash, "%s %x\n", name, content[name])
	}
	contentID, contentIDAge = fmt.Sprintf("%016x", hash.Sum64()), time.Now()
	return content
}

func currentContentID() string {
	if contentID == "" || time.Since(contentIDAge) > contentIDLifetime {
		currentContent()
	}
	return contentID
}

func compareContent(local, remote map[string]uint64) error {
	var different []string
	for name, sum := range local {
		if other, ok := remote[name]; !ok || other != sum {
			different = append(different, name)
		}
	}
	for name := range remote {
		if _, ok := local[name]; !ok {
			different = append(different, name)
		}
	}
	if len(different) == 0 {
		return nil
	}
	sort.Strings(different)
	text := "The players have different game files:"
	for i, name := range different {
		if i == shownDifferences {
			text += fmt.Sprintf("\nand %d more", len(different)-i)
			break
		}
		if letters := []rune(name); len(letters) > 40 {
			name = string(letters[:40]) + "..."
		}
		text += "\n" + name
	}
	return Error(text)
}
