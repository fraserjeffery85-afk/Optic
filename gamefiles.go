package main

// Game-file switches for MX Bikes: the texture_quality line in global.ini and
// the DirtWorks graphics overhaul. Everything here is portable (and tested);
// the Windows side only finds folders and decides when the game is closed.

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

/* ------------------------------ texture_quality ------------------------------ */

// TextureLevels are MX Bikes' texture_quality values (4 = compressed, the game's
// default, which is what "off" gives by removing the line).
var TextureLevels = []struct {
	Level int    `json:"level"`
	Name  string `json:"name"`
}{
	{0, "0 - uncompressed, OpenGL default"},
	{1, "1 - uncompressed, 32 bits (best quality)"},
	{2, "2 - uncompressed, 16 bits"},
	{3, "3 - compressed, OpenGL driver"},
}

var reTexLine = regexp.MustCompile(`(?i)^\s*texture_quality\s*=\s*(-?\d+)\s*$`)
var reSection = regexp.MustCompile(`^\s*\[([^\]]*)\]\s*$`)

func iniNewline(s string) string {
	if strings.Contains(s, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// iniTextureQuality returns the texture_quality value in the [core] section.
func iniTextureQuality(content string) (int, bool) {
	section := ""
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		if m := reSection.FindStringSubmatch(line); m != nil {
			section = strings.ToLower(strings.TrimSpace(m[1]))
			continue
		}
		if section == "core" {
			if m := reTexLine.FindStringSubmatch(line); m != nil {
				v, _ := strconv.Atoi(m[1])
				return v, true
			}
		}
	}
	return 0, false
}

// iniSetTextureQuality writes texture_quality=level into [core] (creating the
// section if needed), or removes the line when level < 0. Every other line and
// the file's line endings are kept as they were.
func iniSetTextureQuality(content string, level int) string {
	nl := iniNewline(content)
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	trailing := len(lines) > 0 && lines[len(lines)-1] == ""
	if trailing {
		lines = lines[:len(lines)-1]
	}
	out := make([]string, 0, len(lines)+3)
	section, coreAt, done := "", -1, false
	for _, line := range lines {
		if m := reSection.FindStringSubmatch(line); m != nil {
			section = strings.ToLower(strings.TrimSpace(m[1]))
			out = append(out, line)
			if section == "core" && coreAt < 0 {
				coreAt = len(out)
			}
			continue
		}
		if section == "core" && reTexLine.MatchString(line) {
			if level >= 0 && !done {
				out = append(out, "texture_quality="+strconv.Itoa(level))
				done = true
			}
			continue // removed, or a duplicate
		}
		out = append(out, line)
	}
	if level >= 0 && !done {
		entry := "texture_quality=" + strconv.Itoa(level)
		if coreAt >= 0 {
			// after the last setting of [core], before any blank lines that end it
			end := coreAt
			for i := coreAt; i < len(out); i++ {
				if reSection.MatchString(out[i]) {
					break
				}
				if strings.TrimSpace(out[i]) != "" {
					end = i + 1
				}
			}
			out = append(out[:end], append([]string{entry}, out[end:]...)...)
		} else {
			for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
				out = out[:len(out)-1]
			}
			if len(out) > 0 {
				out = append(out, "")
			}
			out = append(out, "[core]", entry)
		}
	}
	s := strings.Join(out, nl)
	if trailing || (level >= 0 && !done) {
		s += nl
	}
	return s
}

type TextureState struct {
	Found bool   `json:"found"` // global.ini exists
	On    bool   `json:"on"`    // texture_quality is set (to anything but 4)
	Level int    `json:"level"` // current value when set
	File  string `json:"file"`
}

func textureState(iniPath string) TextureState {
	b, err := os.ReadFile(iniPath)
	if err != nil {
		return TextureState{File: iniPath}
	}
	v, ok := iniTextureQuality(string(b))
	return TextureState{Found: true, On: ok && v != 4, Level: v, File: iniPath}
}

// setTextureQuality edits global.ini safely: a one-off backup of the original
// next to it, then write to a temporary file and swap it in.
func setTextureQuality(iniPath string, level int) error {
	b, err := os.ReadFile(iniPath)
	if err != nil {
		return errors.New("couldn't read MX Bikes' global.ini (" + err.Error() + "). Start MX Bikes once so it creates it")
	}
	updated := iniSetTextureQuality(string(b), level)
	if updated == string(b) {
		return nil
	}
	backup := iniPath + ".optic-backup"
	if _, err := os.Stat(backup); os.IsNotExist(err) {
		os.WriteFile(backup, b, 0o644)
	}
	tmp := iniPath + ".optic-tmp"
	if err := os.WriteFile(tmp, []byte(updated), 0o644); err != nil {
		return errors.New("couldn't save global.ini: " + err.Error())
	}
	if err := os.Rename(tmp, iniPath); err != nil {
		os.Remove(tmp)
		return errors.New("couldn't save global.ini: " + err.Error())
	}
	return nil
}

/* --------------------------------- DirtWorks --------------------------------- */

// The files DirtWorks puts next to mxbikes.exe. dwReplaces are the game's own
// files it overwrites; their originals are needed to switch it off.
var dwFiles = []string{"opengl32.dll", "soft_oal.dll", "soft_oal_game.dll", filepath.Join("plugins", "dirtworks-replay.dlo")}
var dwReplaces = []string{"soft_oal.dll"}

// Kept inside the game folder (same drive, so switching is an instant rename).
// MX Bikes doesn't load anything from here.
const dwStoreName = "Optic switch"

func dwStore(folder, set string) string { return filepath.Join(folder, dwStoreName, set) }

type DirtWorksState struct {
	Installed bool     `json:"installed"`
	On        bool     `json:"on"`
	Ready     bool     `json:"ready"`     // the original files are saved, so it can be switched
	Missing   []string `json:"missing"`   // originals still needed
	Originals []string `json:"originals"` // files put back when DirtWorks is off
}

type markCache struct {
	size, mod int64
	has       bool
}

var (
	markMu sync.Mutex
	marks  = map[string]markCache{}
)

// fileHas reports whether a file contains needle (cached by size and date, as
// the state is asked for several times a second).
func fileHas(path string, needle string) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return false
	}
	key := path + "\x00" + needle
	markMu.Lock()
	c, ok := marks[key]
	markMu.Unlock()
	if ok && c.size == fi.Size() && c.mod == fi.ModTime().UnixNano() {
		return c.has
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	has := bytes.Contains(b, []byte(needle))
	markMu.Lock()
	marks[key] = markCache{fi.Size(), fi.ModTime().UnixNano(), has}
	markMu.Unlock()
	return has
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func isDirtWorksDLL(path string) bool { return fileHas(path, "Dirtworks") }

// dwNames are the file names (with folder) that can be swapped.
func dwName(name string) string {
	for _, f := range dwFiles {
		if strings.EqualFold(filepath.ToSlash(f), filepath.ToSlash(name)) || strings.EqualFold(filepath.Base(f), name) {
			return f
		}
	}
	return ""
}

// storedOriginals lists the files kept in "Optic switch\Original".
func storedOriginals(folder string) []string {
	out := []string{}
	for _, f := range dwFiles {
		if exists(filepath.Join(dwStore(folder, "Original"), f)) {
			out = append(out, f)
		}
	}
	return out
}

func dirtWorksState(folder string) DirtWorksState {
	if folder == "" {
		return DirtWorksState{}
	}
	game := filepath.Join(folder, "opengl32.dll")
	// The original opengl32.dll can be a DirtWorks-style renderer itself, so
	// "off" is told apart by being the saved original, not by its contents.
	origGL := filepath.Join(dwStore(folder, "Original"), "opengl32.dll")
	on := isDirtWorksDLL(game) && !(exists(origGL) && sameFile(game, origGL))
	stored := exists(filepath.Join(dwStore(folder, "DirtWorks"), "opengl32.dll"))
	st := DirtWorksState{Installed: on || stored, On: on, Missing: []string{}, Originals: storedOriginals(folder)}
	if !st.Installed {
		return st
	}
	if on {
		for _, f := range dwReplaces {
			if exists(filepath.Join(folder, f)) && !exists(filepath.Join(dwStore(folder, "Original"), f)) {
				st.Missing = append(st.Missing, f)
			}
		}
	}
	st.Ready = len(st.Missing) == 0
	return st
}

type hashCache struct {
	size, mod int64
	sum       string
}

var hashes = map[string]hashCache{}

// cachedHash is fileHash, remembered by size and date.
func cachedHash(p string) string {
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() {
		return ""
	}
	markMu.Lock()
	c, ok := hashes[p]
	markMu.Unlock()
	if ok && c.size == fi.Size() && c.mod == fi.ModTime().UnixNano() {
		return c.sum
	}
	sum, err := fileHash(p)
	if err != nil {
		return ""
	}
	markMu.Lock()
	hashes[p] = hashCache{fi.Size(), fi.ModTime().UnixNano(), sum}
	markMu.Unlock()
	return sum
}

func sameFile(a, b string) bool {
	fa, ea := os.Stat(a)
	fb, eb := os.Stat(b)
	if ea != nil || eb != nil || fa.Size() != fb.Size() {
		return false
	}
	ha := cachedHash(a)
	return ha != "" && ha == cachedHash(b)
}

func fileHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".optic-tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// saveDirtWorksOriginal stores the game's original copy of a file DirtWorks
// replaced (e.g. the soft_oal.dll or opengl32.dll saved on the desktop before
// installing it). While DirtWorks is off, the file also goes straight into the
// game folder, so "off" matches the saved originals.
func saveDirtWorksOriginal(folder, src string) (string, error) {
	want := dwName(filepath.Base(src))
	if want == "" {
		names := []string{}
		for _, f := range dwFiles {
			names = append(names, filepath.Base(f))
		}
		return "", fmt.Errorf("that's %s. Optic can keep the originals of %s", filepath.Base(src), strings.Join(names, ", "))
	}
	st := dirtWorksState(folder)
	dwCopy := filepath.Join(dwStore(folder, "DirtWorks"), want)
	if st.On {
		dwCopy = filepath.Join(folder, want)
	}
	if exists(dwCopy) && sameFile(src, dwCopy) {
		return "", errors.New("that " + filepath.Base(want) + " is the one DirtWorks installed, not the original. Pick the copy you saved before installing DirtWorks")
	}
	if err := copyFile(src, filepath.Join(dwStore(folder, "Original"), want)); err != nil {
		return "", errors.New("couldn't save the original " + filepath.Base(want) + ": " + err.Error())
	}
	if st.Installed && !st.On {
		if err := copyFile(src, filepath.Join(folder, want)); err != nil {
			return "", errors.New("saved the original " + filepath.Base(want) + ", but couldn't put it in the game folder. Make sure MX Bikes is closed (" + err.Error() + ")")
		}
	}
	return want, nil
}

// removeDirtWorksOriginal forgets a saved original (not the required ones).
// While DirtWorks is off the file also leaves the game folder.
func removeDirtWorksOriginal(folder, name string) error {
	f := dwName(name)
	if f == "" {
		return errors.New("unknown file")
	}
	for _, r := range dwReplaces {
		if r == f {
			return errors.New(filepath.Base(f) + " is needed to switch DirtWorks off, so it can't be removed")
		}
	}
	st := dirtWorksState(folder)
	orig := filepath.Join(dwStore(folder, "Original"), f)
	if st.Installed && !st.On && sameFile(filepath.Join(folder, f), orig) {
		if err := os.Remove(filepath.Join(folder, f)); err != nil {
			return errors.New("couldn't remove it from the game folder. Make sure MX Bikes is closed (" + err.Error() + ")")
		}
	}
	return os.Remove(orig)
}

// fileMoves performs renames in order and can undo them if a later step fails.
type fileMoves struct{ done [][2]string }

func (m *fileMoves) move(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if exists(dst) {
		return errors.New(filepath.Base(dst) + " is in the way")
	}
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	m.done = append(m.done, [2]string{src, dst})
	return nil
}

func (m *fileMoves) undo() {
	for i := len(m.done) - 1; i >= 0; i-- {
		os.Rename(m.done[i][1], m.done[i][0])
	}
	m.done = nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func lockedHint(err error) error {
	return errors.New("couldn't move the DirtWorks files. Make sure MX Bikes is closed and try again. (" + err.Error() + ")")
}

// setDirtWorks switches DirtWorks on or off by moving its files between the
// game folder and "Optic switch\DirtWorks", and putting the game's originals
// (kept in "Optic switch\Original") back. If anything fails midway, every file
// goes back where it was.
func setDirtWorks(folder string, on bool) error {
	st := dirtWorksState(folder)
	if !st.Installed {
		return errors.New("DirtWorks isn't installed in this game's folder")
	}
	if st.On == on {
		return nil
	}
	dw, orig := dwStore(folder, "DirtWorks"), dwStore(folder, "Original")
	trash := filepath.Join(folder, dwStoreName, ".old")
	os.RemoveAll(trash)
	m := &fileMoves{}

	if !on {
		if !st.Ready {
			return errors.New("Optic needs the game's original " + strings.Join(st.Missing, ", ") + " first. Click \"Set up\" and pick the copy you saved before installing DirtWorks")
		}
		for _, f := range dwFiles {
			src := filepath.Join(folder, f)
			if !exists(src) {
				continue
			}
			dst := filepath.Join(dw, f)
			if exists(dst) { // an older stored copy: replaced by what's installed now
				if err := m.move(dst, filepath.Join(trash, f)); err != nil {
					m.undo()
					return lockedHint(err)
				}
			}
			if err := m.move(src, dst); err != nil {
				m.undo()
				return lockedHint(err)
			}
		}
		var copied []string
		for _, f := range storedOriginals(folder) {
			if err := copyFile(filepath.Join(orig, f), filepath.Join(folder, f)); err != nil {
				os.Remove(filepath.Join(folder, f))
				for _, c := range copied {
					os.Remove(filepath.Join(folder, c))
				}
				m.undo()
				return lockedHint(err)
			}
			copied = append(copied, f)
		}
		os.RemoveAll(trash)
		return nil
	}

	// switching on: the game's copies of the files DirtWorks replaces (the
	// required ones, and any other saved originals) go to "Original"
	if p := filepath.Join(folder, "opengl32.dll"); exists(p) && !exists(filepath.Join(orig, "opengl32.dll")) {
		return errors.New("another opengl32.dll is in the game folder (ReShade uses the same file name). Switch ReShade off first")
	}
	for _, f := range dwFiles {
		cur := filepath.Join(folder, f)
		if !exists(cur) || !(exists(filepath.Join(orig, f)) || contains(dwReplaces, f)) {
			continue
		}
		// the game's own copy: keep it as the original (a newer one, e.g. after a
		// Steam update, replaces the stored copy)
		if exists(filepath.Join(orig, f)) {
			if err := m.move(filepath.Join(orig, f), filepath.Join(trash, "Original", f)); err != nil {
				m.undo()
				return lockedHint(err)
			}
		}
		if err := m.move(cur, filepath.Join(orig, f)); err != nil {
			m.undo()
			return lockedHint(err)
		}
	}
	for _, f := range dwFiles {
		src := filepath.Join(dw, f)
		if !exists(src) {
			continue
		}
		dst := filepath.Join(folder, f)
		if exists(dst) {
			if err := m.move(dst, filepath.Join(trash, f)); err != nil {
				m.undo()
				return lockedHint(err)
			}
		}
		if err := m.move(src, dst); err != nil {
			m.undo()
			return lockedHint(err)
		}
	}
	os.RemoveAll(trash)
	return nil
}
