package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextureQualityIni(t *testing.T) {
	user := "[profile]\r\nlastprofile=OB\r\nnickname=OB | SRT x DGS\r\n\r\n[mods]\r\nfolder=N:\\PiBoSo\\MX Bikes\\mods\r\n\r\n[core]\r\nreplay=512\r\ntexture_quality=0"
	if v, ok := iniTextureQuality(user); !ok || v != 0 {
		t.Fatalf("read: %v %v", v, ok)
	}
	off := iniSetTextureQuality(user, -1)
	if strings.Contains(off, "texture_quality") || !strings.Contains(off, "replay=512") || !strings.Contains(off, "\r\n") {
		t.Fatalf("remove: %q", off)
	}
	if _, ok := iniTextureQuality(off); ok {
		t.Fatal("still set after removing")
	}
	on := iniSetTextureQuality(off, 1)
	if v, ok := iniTextureQuality(on); !ok || v != 1 {
		t.Fatalf("add back: %q", on)
	}
	if !strings.Contains(on, "replay=512\r\ntexture_quality=1") {
		t.Fatalf("should sit in [core]: %q", on)
	}
	if strings.Contains(strings.ReplaceAll(on, "\r\n", ""), "\n") {
		t.Fatalf("mixed line endings: %q", on)
	}
	// change value in place, everything else untouched
	if got := iniSetTextureQuality(user, 3); got != strings.Replace(user, "texture_quality=0", "texture_quality=3", 1) {
		t.Fatalf("change: %q", got)
	}
	// no [core] section yet
	noCore := "[profile]\nlastprofile=OB\n"
	got := iniSetTextureQuality(noCore, 0)
	if got != "[profile]\nlastprofile=OB\n\n[core]\ntexture_quality=0\n" {
		t.Fatalf("create core: %q", got)
	}
	// only [core] is looked at; spaces and case are tolerated; duplicates removed
	odd := "[other]\ntexture_quality=2\n[Core]\nTexture_Quality = 2\ntexture_quality=1\n[x]\na=1\n"
	if v, ok := iniTextureQuality(odd); !ok || v != 2 {
		t.Fatalf("odd read: %v %v", v, ok)
	}
	got = iniSetTextureQuality(odd, -1)
	if got != "[other]\ntexture_quality=2\n[Core]\n[x]\na=1\n" {
		t.Fatalf("odd remove: %q", got)
	}
	// insertion goes before the blank line that ends [core]
	got = iniSetTextureQuality("[core]\nreplay=512\n\n[mods]\nfolder=x\n", 0)
	if got != "[core]\nreplay=512\ntexture_quality=0\n\n[mods]\nfolder=x\n" {
		t.Fatalf("insert: %q", got)
	}
}

func TestSetTextureQualityFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "global.ini")
	os.WriteFile(p, []byte("[core]\nreplay=512\n"), 0o644)
	if s := textureState(p); !s.Found || s.On {
		t.Fatalf("state: %+v", s)
	}
	if err := setTextureQuality(p, 0); err != nil {
		t.Fatal(err)
	}
	if s := textureState(p); !s.On || s.Level != 0 {
		t.Fatalf("after on: %+v", s)
	}
	if b, _ := os.ReadFile(p + ".optic-backup"); string(b) != "[core]\nreplay=512\n" {
		t.Fatalf("backup: %q", b)
	}
	setTextureQuality(p, -1)
	if b, _ := os.ReadFile(p); string(b) != "[core]\nreplay=512\n" {
		t.Fatalf("after off: %q", b)
	}
	if err := setTextureQuality(filepath.Join(dir, "missing.ini"), 0); err == nil {
		t.Fatal("expected an error for a missing global.ini")
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

// A game folder as it is after installing DirtWorks (with ReShade parked as .off).
func dirtWorksGame(t *testing.T) string {
	g := t.TempDir()
	write(t, filepath.Join(g, "mxbikes.exe"), "game")
	write(t, filepath.Join(g, "opengl32.dll"), "Dirtworks renderer; looks for ReShade.ini")
	write(t, filepath.Join(g, "opengl32.dll.off"), "ReShade by crosire")
	write(t, filepath.Join(g, "ReShade.ini"), "")
	write(t, filepath.Join(g, "soft_oal.dll"), "Holeshot sound")
	write(t, filepath.Join(g, "soft_oal_game.dll"), "openal soft")
	write(t, filepath.Join(g, "plugins", "dirtworks-replay.dlo"), "dof")
	write(t, filepath.Join(g, "plugins", "mxbmrp3.dlo"), "hud")
	write(t, filepath.Join(g, "dirtworks-rtx", "dirtworks-rtx.ini"), "settings")
	return g
}

func TestDirtWorksSwitch(t *testing.T) {
	g := dirtWorksGame(t)
	desk := t.TempDir()
	write(t, filepath.Join(desk, "soft_oal.dll"), "original openal")

	st := dirtWorksState(g)
	if !st.Installed || !st.On || st.Ready || len(st.Missing) != 1 {
		t.Fatalf("installed state: %+v", st)
	}
	if rs := reshadeState(g); rs.On || !rs.Installed {
		t.Fatalf("DirtWorks' opengl32.dll must not count as ReShade: %+v", rs)
	}
	if err := setDirtWorks(g, false); err == nil {
		t.Fatal("switching off without the original should be refused")
	}
	// wrong picks are refused
	write(t, filepath.Join(desk, "wrong.dll"), "x")
	if _, err := saveDirtWorksOriginal(g, filepath.Join(desk, "wrong.dll")); err == nil {
		t.Fatal("accepted the wrong file name")
	}
	write(t, filepath.Join(desk, "dw", "soft_oal.dll"), "Holeshot sound")
	if _, err := saveDirtWorksOriginal(g, filepath.Join(desk, "dw", "soft_oal.dll")); err == nil {
		t.Fatal("accepted DirtWorks' own soft_oal.dll as the original")
	}
	if _, err := saveDirtWorksOriginal(g, filepath.Join(desk, "soft_oal.dll")); err != nil {
		t.Fatal(err)
	}
	if !dirtWorksState(g).Ready {
		t.Fatal("should be ready after saving the original")
	}

	// OFF
	if err := setDirtWorks(g, false); err != nil {
		t.Fatal(err)
	}
	if st := dirtWorksState(g); !st.Installed || st.On {
		t.Fatalf("after off: %+v", st)
	}
	for f, want := range map[string]string{
		"soft_oal.dll":                          "original openal",
		"opengl32.dll":                          "<missing>",
		"soft_oal_game.dll":                     "<missing>",
		"plugins/dirtworks-replay.dlo":          "<missing>",
		"plugins/mxbmrp3.dlo":                   "hud",
		"opengl32.dll.off":                      "ReShade by crosire",
		"dirtworks-rtx/dirtworks-rtx.ini":       "settings",
		dwStoreName + "/DirtWorks/opengl32.dll": "Dirtworks renderer; looks for ReShade.ini",
		dwStoreName + "/DirtWorks/plugins/dirtworks-replay.dlo": "dof",
	} {
		if got := read(filepath.Join(g, filepath.FromSlash(f))); got != want {
			t.Fatalf("after off, %s = %q, want %q", f, got, want)
		}
	}
	// ReShade can now be switched on and back off
	if err := setReShade(g, true); err != nil {
		t.Fatal(err)
	}
	if err := setDirtWorks(g, true); err == nil {
		t.Fatal("DirtWorks must not replace ReShade's opengl32.dll")
	}
	if read(filepath.Join(g, "opengl32.dll")) != "ReShade by crosire" {
		t.Fatal("ReShade's DLL was touched")
	}
	if err := setReShade(g, false); err != nil {
		t.Fatal(err)
	}

	// ON again
	if err := setDirtWorks(g, true); err != nil {
		t.Fatal(err)
	}
	if st := dirtWorksState(g); !st.On || !st.Ready {
		t.Fatalf("after on: %+v", st)
	}
	for f, want := range map[string]string{
		"soft_oal.dll":                         "Holeshot sound",
		"opengl32.dll":                         "Dirtworks renderer; looks for ReShade.ini",
		"plugins/dirtworks-replay.dlo":         "dof",
		"soft_oal_game.dll":                    "openal soft",
		dwStoreName + "/Original/soft_oal.dll": "original openal",
		"opengl32.dll.off":                     "ReShade by crosire",
	} {
		if got := read(filepath.Join(g, filepath.FromSlash(f))); got != want {
			t.Fatalf("after on, %s = %q, want %q", f, got, want)
		}
	}
	// and off/on once more (stored copies get replaced, nothing piles up)
	if err := setDirtWorks(g, false); err != nil {
		t.Fatal(err)
	}
	if err := setDirtWorks(g, true); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(g, dwStoreName, ".old")) {
		t.Fatal("left-over files")
	}
}

func TestReShadeNeverOverwrites(t *testing.T) {
	g := dirtWorksGame(t)
	// the old bug: DirtWorks' DLL counted as ReShade, so "off" renamed it over ReShade's .off
	if err := setReShade(g, false); err != nil {
		t.Fatal(err)
	}
	if read(filepath.Join(g, "opengl32.dll.off")) != "ReShade by crosire" || read(filepath.Join(g, "opengl32.dll")) == "<missing>" {
		t.Fatal("ReShade switch touched DirtWorks' files")
	}
	if err := setReShade(g, true); err == nil {
		t.Fatal("ReShade must not be switched on over DirtWorks' opengl32.dll")
	}
	if read(filepath.Join(g, "opengl32.dll.off")) != "ReShade by crosire" {
		t.Fatal("ReShade's DLL was lost")
	}
}

func TestDirtWorksUndoOnFailure(t *testing.T) {
	g := dirtWorksGame(t)
	write(t, filepath.Join(g, dwStoreName, "Original", "soft_oal.dll"), "original openal")
	// make the last copy step fail: a directory where the original must go
	os.Remove(filepath.Join(g, dwStoreName, "Original", "soft_oal.dll"))
	os.MkdirAll(filepath.Join(g, dwStoreName, "Original", "soft_oal.dll"), 0o755)
	if err := setDirtWorks(g, false); err == nil {
		t.Fatal("expected a failure")
	}
	if read(filepath.Join(g, "opengl32.dll")) != "Dirtworks renderer; looks for ReShade.ini" || read(filepath.Join(g, "soft_oal.dll")) != "Holeshot sound" || read(filepath.Join(g, "plugins", "dirtworks-replay.dlo")) != "dof" {
		t.Fatal("files weren't put back after the failure")
	}
}

// The person's "original" opengl32.dll can itself be an older DirtWorks-style
// renderer: off must put it back, and still count as off.
func TestDirtWorksOriginalRenderer(t *testing.T) {
	g := dirtWorksGame(t)
	desk := t.TempDir()
	write(t, filepath.Join(desk, "soft_oal.dll"), "original openal")
	write(t, filepath.Join(desk, "opengl32.dll"), "older renderer, as Dirtworks does it")
	write(t, filepath.Join(desk, "readme.txt"), "x")
	if _, err := saveDirtWorksOriginal(g, filepath.Join(desk, "readme.txt")); err == nil {
		t.Fatal("accepted a file DirtWorks doesn't use")
	}
	for _, f := range []string{"soft_oal.dll", "opengl32.dll"} {
		if _, err := saveDirtWorksOriginal(g, filepath.Join(desk, f)); err != nil {
			t.Fatal(err)
		}
	}
	st := dirtWorksState(g)
	if !st.On || !st.Ready || strings.Join(st.Originals, ",") != "opengl32.dll,soft_oal.dll" {
		t.Fatalf("state: %+v", st)
	}
	for round := 0; round < 2; round++ {
		if err := setDirtWorks(g, false); err != nil {
			t.Fatal(err)
		}
		if st := dirtWorksState(g); st.On || !st.Installed {
			t.Fatalf("round %d: should read as off with the original renderer in place: %+v", round, st)
		}
		if read(filepath.Join(g, "opengl32.dll")) != "older renderer, as Dirtworks does it" || read(filepath.Join(g, "soft_oal.dll")) != "original openal" {
			t.Fatalf("round %d: originals not put back", round)
		}
		if read(filepath.Join(g, "soft_oal_game.dll")) != "<missing>" || read(filepath.Join(g, "opengl32.dll.off")) != "ReShade by crosire" {
			t.Fatalf("round %d: wrong files after off", round)
		}
		if err := setReShade(g, true); err == nil {
			t.Fatal("ReShade must not replace the original opengl32.dll")
		}
		if err := setDirtWorks(g, true); err != nil {
			t.Fatal(err)
		}
		if st := dirtWorksState(g); !st.On {
			t.Fatalf("round %d: should be on: %+v", round, st)
		}
		if read(filepath.Join(g, "opengl32.dll")) != "Dirtworks renderer; looks for ReShade.ini" || read(filepath.Join(g, "soft_oal.dll")) != "Holeshot sound" {
			t.Fatalf("round %d: DirtWorks files not back", round)
		}
		if read(filepath.Join(g, dwStoreName, "Original", "opengl32.dll")) != "older renderer, as Dirtworks does it" {
			t.Fatalf("round %d: original lost", round)
		}
	}
	// adding an original while off puts it in the game folder; removing takes it out
	setDirtWorks(g, false)
	if err := removeDirtWorksOriginal(g, "opengl32.dll"); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(g, "opengl32.dll")) || dirtWorksState(g).On {
		t.Fatal("removing the original while off should leave no opengl32.dll")
	}
	if err := removeDirtWorksOriginal(g, "soft_oal.dll"); err == nil {
		t.Fatal("the required original must not be removable")
	}
	if _, err := saveDirtWorksOriginal(g, filepath.Join(desk, "opengl32.dll")); err != nil {
		t.Fatal(err)
	}
	if read(filepath.Join(g, "opengl32.dll")) != "older renderer, as Dirtworks does it" || dirtWorksState(g).On {
		t.Fatal("adding the original while off should put it in place and stay off")
	}
	// DirtWorks' own copy is refused as an original (while off: compared with the parked copy)
	write(t, filepath.Join(desk, "dw", "opengl32.dll"), "Dirtworks renderer; looks for ReShade.ini")
	if _, err := saveDirtWorksOriginal(g, filepath.Join(desk, "dw", "opengl32.dll")); err == nil {
		t.Fatal("accepted DirtWorks' own opengl32.dll as an original")
	}
}
