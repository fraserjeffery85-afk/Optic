//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/windows"
)

// uiFiles is what the "MX Bikes files" card shows.
type uiFiles struct {
	Textures   TextureState   `json:"textures"`
	TexLevel   int            `json:"texLevel"`   // level used when switched on
	TexPending string         `json:"texPending"` // "" | "off" | "0".."3"
	DirtWorks  DirtWorksState `json:"dirtworks"`
	DWPending  string         `json:"dwPending"` // "" | "on" | "off"
}

func isMXBikes(g Game) bool { return g.Exe == "mxbikes.exe" }

func mxbGlobalINI() string {
	return filepath.Join(documentsDir(), "PiBoSo", "MX Bikes", "global.ini")
}

func desktopDir() string {
	p, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		h, _ := os.UserHomeDir()
		return filepath.Join(h, "Desktop")
	}
	return p
}

func gameFiles(g Game) *uiFiles {
	if !isMXBikes(g) {
		return nil
	}
	return &uiFiles{
		Textures: textureState(mxbGlobalINI()), TexLevel: g.TexLevel, TexPending: g.TexPending,
		DirtWorks: dirtWorksState(g.Folder), DWPending: g.DWPending,
	}
}

func (a *App) gameAt(i int) (Game, error) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if i < 0 || i >= len(a.cfg.Games) {
		return Game{}, errors.New("add a game first")
	}
	return a.cfg.Games[i], nil
}

// updateGame changes the stored game i, if it's still the same game.
func (a *App) updateGame(i int, exe string, f func(g *Game)) {
	cfgMu.Lock()
	if i < len(a.cfg.Games) && a.cfg.Games[i].Exe == exe {
		f(&a.cfg.Games[i])
	}
	cfgMu.Unlock()
	a.markDirty()
}

// setTextures turns MX Bikes' texture_quality on (at level) or off (the game's
// default). global.ini is only edited while the game is closed.
func (a *App) setTextures(i int, on bool, level int) error {
	g, err := a.gameAt(i)
	if err != nil {
		return err
	}
	if !isMXBikes(g) {
		return errors.New("texture quality is an MX Bikes setting")
	}
	if level < 0 || level > 3 {
		return errors.New("unknown texture quality")
	}
	want := -1
	if on {
		want = level
	}
	pending := ""
	if runningProcesses()[g.Exe] {
		pending = "off"
		if on {
			pending = strconv.Itoa(level)
		}
		if st := textureState(mxbGlobalINI()); st.On == on && (!on || st.Level == level) {
			pending = "" // already like that
		}
	} else if err := setTextureQuality(mxbGlobalINI(), want); err != nil {
		return err
	}
	a.updateGame(i, g.Exe, func(x *Game) { x.TexLevel = level; x.TexPending = pending })
	logf("texture_quality %d for %s (pending=%q)", want, g.Name, pending)
	return nil
}

// switchDirtWorks does the DirtWorks switch for a closed game and keeps ReShade
// in step: both use opengl32.dll, so ReShade is off while DirtWorks is on, and
// comes back on after DirtWorks is switched off if Photo setup is chosen.
func switchDirtWorks(g Game, on bool) (string, error) {
	note := ""
	if on {
		if rs := reshadeState(g.Folder); rs.On && rs.DLL == "opengl32.dll" {
			if err := setReShade(g.Folder, false); err != nil {
				return "", err
			}
			note = "ReShade was switched off: it uses the same file as DirtWorks (opengl32.dll)."
		}
	}
	if err := setDirtWorks(g.Folder, on); err != nil {
		return "", err
	}
	if !on && g.Setup == "photo" {
		if rs := reshadeState(g.Folder); rs.Installed && !rs.On && setReShade(g.Folder, true) == nil {
			note = "ReShade is back on for Photo setup."
		}
	}
	return note, nil
}

func (a *App) setDirtWorksSwitch(i int, on bool) (string, error) {
	g, err := a.gameAt(i)
	if err != nil {
		return "", err
	}
	st := dirtWorksState(g.Folder)
	if !st.Installed {
		return "", errors.New("DirtWorks isn't installed in " + g.Name + "'s folder")
	}
	if !on && !st.Ready {
		return "", errors.New("Optic needs the game's original " + joinList(st.Missing) + " first. Click \"Set up\" and pick the copy you saved before installing DirtWorks")
	}
	if runningProcesses()[g.Exe] {
		pending := map[bool]string{true: "on", false: "off"}[on]
		if st.On == on {
			pending = ""
		}
		a.updateGame(i, g.Exe, func(x *Game) { x.DWPending = pending })
		return "", nil
	}
	note, err := switchDirtWorks(g, on)
	if err != nil {
		return "", err
	}
	a.updateGame(i, g.Exe, func(x *Game) { x.DWPending = "" })
	logf("DirtWorks %v for %s", on, g.Name)
	return note, nil
}

// setupDirtWorks saves the game's original files that DirtWorks replaced. It
// looks on the desktop first (where DirtWorks' instructions say to keep them),
// then asks.
func (a *App) setupDirtWorks(i int) (string, error) {
	g, err := a.gameAt(i)
	if err != nil {
		return "", err
	}
	if !dirtWorksState(g.Folder).Installed {
		return "", errors.New("DirtWorks isn't installed in " + g.Name + "'s folder")
	}
	var saved []string
	for _, f := range dirtWorksState(g.Folder).Missing {
		auto := filepath.Join(desktopDir(), f)
		if name, err := saveDirtWorksOriginal(g.Folder, auto); err == nil {
			saved = append(saved, name+" (found on your Desktop)")
			continue
		}
		path, ok := openFileDialog(a.hwnd, "Pick the game's original "+f+" (saved before installing DirtWorks)",
			[][2]string{{f, f}, {"DLL files (*.dll)", "*.dll"}}, desktopDir())
		if !ok {
			return "", errors.New("")
		}
		name, err := saveDirtWorksOriginal(g.Folder, path)
		if err != nil {
			return "", err
		}
		saved = append(saved, name)
	}
	logf("DirtWorks originals saved for %s: %v", g.Name, saved)
	if len(saved) == 0 {
		return "The DirtWorks switch is ready.", nil
	}
	return "Saved the original " + joinList(saved) + ". The DirtWorks switch is ready.", nil
}

// addDirtWorksOriginal saves another original file (such as the opengl32.dll
// that was in the game folder before DirtWorks), put back when it's off.
func (a *App) addDirtWorksOriginal(i int) (string, error) {
	g, err := a.gameAt(i)
	if err != nil {
		return "", err
	}
	st := dirtWorksState(g.Folder)
	if !st.Installed {
		return "", errors.New("DirtWorks isn't installed in " + g.Name + "'s folder")
	}
	if !st.On && runningProcesses()[g.Exe] {
		return "", errors.New("close " + g.Name + " first: while DirtWorks is off, the file goes straight into the game folder")
	}
	path, ok := openFileDialog(a.hwnd, "Pick an original file from before you installed DirtWorks",
		[][2]string{{"Files DirtWorks replaces", "opengl32.dll;soft_oal.dll;soft_oal_game.dll;dirtworks-replay.dlo"}, {"All files (*.*)", "*.*"}}, desktopDir())
	if !ok {
		return "", errors.New("")
	}
	name, err := saveDirtWorksOriginal(g.Folder, path)
	if err != nil {
		return "", err
	}
	logf("DirtWorks original added for %s: %s", g.Name, name)
	if st.On {
		return "Saved the original " + filepath.Base(name) + ". It goes back in when you switch DirtWorks off.", nil
	}
	return "Saved the original " + filepath.Base(name) + " and put it in the game folder (DirtWorks is off).", nil
}

func (a *App) removeDirtWorksOriginal(i int, name string) error {
	g, err := a.gameAt(i)
	if err != nil {
		return err
	}
	if st := dirtWorksState(g.Folder); !st.On && runningProcesses()[g.Exe] {
		return errors.New("close " + g.Name + " first: while DirtWorks is off, the file is taken out of the game folder")
	}
	if err := removeDirtWorksOriginal(g.Folder, name); err != nil {
		return err
	}
	logf("DirtWorks original removed for %s: %s", g.Name, name)
	return nil
}

func joinList(s []string) string {
	out := ""
	for i, x := range s {
		if i > 0 {
			out += ", "
		}
		out += x
	}
	return out
}

// applyPendingFiles does texture/DirtWorks switches chosen while the game was
// open, now that it has closed. Returns tray messages.
func (a *App) applyPendingFiles(gi int, g Game) []string {
	var msgs []string
	if g.TexPending != "" {
		level := -1
		if g.TexPending != "off" {
			level, _ = strconv.Atoi(g.TexPending)
		}
		if err := setTextureQuality(mxbGlobalINI(), level); err != nil {
			logf("pending texture switch failed: %v", err)
			msgs = append(msgs, "Couldn't change texture quality: "+err.Error())
		} else if level < 0 {
			msgs = append(msgs, "Sharper textures OFF for "+g.Name+" (game default).")
		} else {
			msgs = append(msgs, "Sharper textures ON for "+g.Name+" (texture_quality="+g.TexPending+").")
		}
		a.updateGame(gi, g.Exe, func(x *Game) { x.TexPending = "" })
	}
	if g.DWPending != "" {
		on := g.DWPending == "on"
		if note, err := switchDirtWorks(g, on); err != nil {
			logf("pending DirtWorks switch failed: %v", err)
			msgs = append(msgs, "Couldn't switch DirtWorks: "+err.Error())
		} else {
			msgs = append(msgs, "DirtWorks switched "+map[bool]string{true: "ON", false: "OFF"}[on]+" for "+g.Name+". "+note)
		}
		a.updateGame(gi, g.Exe, func(x *Game) { x.DWPending = "" })
	}
	return msgs
}
