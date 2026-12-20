package main

// The ReShade switch (portable so it can be tested with the DirtWorks switch).

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

/* --------------------------- ReShade switch ---------------------------- */

var reshadeDLLs = []string{"opengl32.dll", "dxgi.dll", "d3d9.dll", "d3d10.dll", "d3d11.dll", "d3d12.dll", "dinput8.dll"}

type ReShadeState struct {
	Installed bool   `json:"installed"`
	On        bool   `json:"on"`
	DLL       string `json:"dll"` // file name, e.g. opengl32.dll
}

type rsCacheEntry struct {
	size int64
	mod  int64
	isRS bool
}

var (
	rsCacheMu sync.Mutex
	rsCache   = map[string]rsCacheEntry{}
)

// isReShadeFile checks the DLL really is ReShade (cached by size+date, since
// it is asked about several times a second).
func isReShadeFile(path string) bool {
	fi, err := os.Stat(path)
	if err != nil {
		return false
	}
	rsCacheMu.Lock()
	e, ok := rsCache[path]
	rsCacheMu.Unlock()
	if ok && e.size == fi.Size() && e.mod == fi.ModTime().UnixNano() {
		return e.isRS
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	// "crosire" (ReShade's author) is in every ReShade build. Just "ReShade" isn't
	// enough: other mods that share the DLL name (DirtWorks) mention ReShade.ini.
	is := bytes.Contains(b, []byte("crosire"))
	rsCacheMu.Lock()
	rsCache[path] = rsCacheEntry{fi.Size(), fi.ModTime().UnixNano(), is}
	rsCacheMu.Unlock()
	return is
}

func reshadeState(folder string) ReShadeState {
	if folder == "" {
		return ReShadeState{}
	}
	if _, err := os.Stat(filepath.Join(folder, "ReShade.ini")); err != nil {
		return ReShadeState{}
	}
	for _, d := range reshadeDLLs {
		p := filepath.Join(folder, d)
		if _, err := os.Stat(p); err == nil && isReShadeFile(p) {
			return ReShadeState{Installed: true, On: true, DLL: d}
		}
		if _, err := os.Stat(p + ".off"); err == nil {
			return ReShadeState{Installed: true, On: false, DLL: d}
		}
	}
	return ReShadeState{}
}

// setReShade switches ReShade on/off by renaming its DLL. Presets, shaders and
// settings are never touched.
func setReShade(folder string, on bool) error {
	st := reshadeState(folder)
	if !st.Installed {
		return errors.New("ReShade isn't installed in this game's folder")
	}
	if st.On == on {
		return nil
	}
	p := filepath.Join(folder, st.DLL)
	var err error
	// never rename over another file: another mod (DirtWorks) can own the same name
	if on {
		if _, e := os.Stat(p); e == nil {
			return errors.New("another " + st.DLL + " (not ReShade) is in the game folder, for example DirtWorks', so ReShade can't be switched on. ReShade uses the same file name")
		}
		err = os.Rename(p+".off", p)
	} else {
		if _, e := os.Stat(p + ".off"); e == nil {
			return errors.New("both " + st.DLL + " and " + st.DLL + ".off are ReShade; remove one of them")
		}
		err = os.Rename(p, p+".off")
	}
	if err != nil {
		return errors.New("couldn't rename " + st.DLL + ". Make sure the game is closed. (" + err.Error() + ")")
	}
	return nil
}
