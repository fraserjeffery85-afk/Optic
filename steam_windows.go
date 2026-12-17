//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// steamLibraries returns every Steam library folder on this PC.
func steamLibraries() []string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	sp, _, err := k.GetStringValue("SteamPath")
	if err != nil || sp == "" {
		return nil
	}
	sp = filepath.Clean(strings.ReplaceAll(sp, "/", `\`))
	libs := []string{sp}
	b, err := os.ReadFile(filepath.Join(sp, "steamapps", "libraryfolders.vdf"))
	if err == nil {
		re := regexp.MustCompile(`"path"\s+"([^"]+)"`)
		for _, m := range re.FindAllSubmatch(b, -1) {
			p := filepath.Clean(strings.ReplaceAll(string(m[1]), `\\`, `\`))
			dup := false
			for _, l := range libs {
				if strings.EqualFold(l, p) {
					dup = true
				}
			}
			if !dup {
				libs = append(libs, p)
			}
		}
	}
	return libs
}

var (
	reInstallDir = regexp.MustCompile(`"installdir"\s+"([^"]+)"`)
	reAppID      = regexp.MustCompile(`"appid"\s+"(\d+)"`)
)

// findSteamGameByExe looks through Steam libraries for a game containing exe.
func findSteamGameByExe(exe string) (folder, appID string) {
	for _, lib := range steamLibraries() {
		manifests, _ := filepath.Glob(filepath.Join(lib, "steamapps", "appmanifest_*.acf"))
		for _, m := range manifests {
			b, err := os.ReadFile(m)
			if err != nil {
				continue
			}
			id := reAppID.FindSubmatch(b)
			dir := reInstallDir.FindSubmatch(b)
			if id == nil || dir == nil {
				continue
			}
			f := filepath.Join(lib, "steamapps", "common", string(dir[1]))
			if _, err := os.Stat(filepath.Join(f, exe)); err == nil {
				return f, string(id[1])
			}
		}
	}
	return "", ""
}

// steamAppIDForFolder finds the app id when the user picked a game exe manually.
func steamAppIDForFolder(folder string) string {
	common := filepath.Dir(folder)
	if !strings.EqualFold(filepath.Base(common), "common") {
		return ""
	}
	steamapps := filepath.Dir(common)
	manifests, _ := filepath.Glob(filepath.Join(steamapps, "appmanifest_*.acf"))
	for _, m := range manifests {
		b, err := os.ReadFile(m)
		if err != nil {
			continue
		}
		dir := reInstallDir.FindSubmatch(b)
		id := reAppID.FindSubmatch(b)
		if dir != nil && id != nil && strings.EqualFold(string(dir[1]), filepath.Base(folder)) {
			return string(id[1])
		}
	}
	return ""
}

func launchGame(g Game) error {
	if g.AppID != "" {
		if shellOpen("open", "steam://rungameid/"+g.AppID, "", "") == nil {
			return nil
		}
	}
	if g.Folder != "" {
		exe := filepath.Join(g.Folder, g.Exe)
		if _, err := os.Stat(exe); err == nil {
			if err := shellOpen("open", exe, "", g.Folder); err != nil {
				return errors.New("couldn't start " + g.Name + " (" + err.Error() + "). Start it from Steam instead - the ReShade switch has already been done")
			}
			return nil
		}
	}
	return errors.New("couldn't start " + g.Name + ". Start it from Steam instead - the ReShade switch has already been done")
}

/* --------------------------- Windows settings --------------------------- */

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func setStartWithWindows(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	_ = k.DeleteValue(legacyAppName)
	if !on {
		err := k.DeleteValue(appName)
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(appName, `"`+exe+`" --minimized`)
}

const icmKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ICM`

func fullRangeUnlocked() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, icmKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("GdiIcmGammaRange")
	return err == nil && v >= 256
}

// unlockFullRange asks for admin once and lets Windows accept stronger curves.
func unlockFullRange() error {
	return shellOpen("runas", "reg.exe",
		`add "HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\ICM" /v GdiIcmGammaRange /t REG_DWORD /d 256 /f`, "")
}

// removeLegacyStartup deletes the old ClearRide "start with Windows" entry.
func removeLegacyStartup() {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if k.DeleteValue(legacyAppName) == nil {
		logf("removed old ClearRide startup entry")
	}
}
