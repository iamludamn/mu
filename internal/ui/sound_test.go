package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSynthesizeKeySoundBanks(t *testing.T) {
	for _, name := range []string{keySoundThocky, keySoundCreamy, keySoundTactile} {
		bank := buildSoundBank(name)
		for _, kind := range []keySoundKind{keyNormal, keySpace, keyEnter, keyBackspace} {
			s := bank.pick(kind)
			if s == nil {
				t.Fatalf("%s kind=%d: nil sound", name, kind)
			}
			if d := s.Duration(); d < 50*time.Millisecond || d > 200*time.Millisecond {
				t.Fatalf("%s kind=%d: unexpected duration %v", name, kind, d)
			}
		}
	}
	if loadSoundBank(keySoundOff) != nil {
		t.Fatal("Off should not load a sound bank")
	}
}

func TestSettingsSubmenuAndKeySoundPlayback(t *testing.T) {
	app, tt := writingTest(t, "# Notes\n\nHello")
	type played struct {
		name string
		kind keySoundKind
	}
	var events []played
	app.sound.onPlay = func(name string, kind keySoundKind) {
		events = append(events, played{name, kind})
		app.sound.lastAt = time.Time{} // disable debounce in fast headless tests
	}

	// Default is Off: typing stays silent.
	tt.Type("a")
	if len(events) != 0 {
		t.Fatalf("expected silence when Off, got %+v", events)
	}

	// Open Settings -> Keyboard sound -> Thocky (2-level submenu).
	if err := tt.Click("Back to library"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Keyboard sound", keySoundThocky); err != nil {
		t.Fatal(err)
	}
	if got := app.Session().KeySound; got != keySoundThocky {
		t.Fatalf("session keySound = %q, want %q", got, keySoundThocky)
	}
	if len(events) != 1 || events[0] != (played{keySoundThocky, keyNormal}) {
		t.Fatalf("selecting sound should play preview, got %+v", events)
	}
	events = nil

	// Re-open the note and type normal text, space, enter, backspace, and IME compose.
	if err := tt.Click("A.md"); err != nil {
		t.Fatal(err)
	}
	tt.Type("x")
	tt.Type(" ")
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyBackspace)
	tt.Compose("ni", 2)
	tt.Key(commandKey(), ui.KeyS) // shortcut must stay silent

	want := []played{
		{keySoundThocky, keyNormal},
		{keySoundThocky, keySpace},
		{keySoundThocky, keyEnter},
		{keySoundThocky, keyBackspace},
		{keySoundThocky, keyNormal},
	}
	if len(events) != len(want) {
		t.Fatalf("played %+v, want %+v", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Fatalf("event %d = %+v, want %+v", i, events[i], want[i])
		}
	}

	// Switch to Off via Settings submenu.
	if err := tt.Click("Back to library"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Keyboard sound", keySoundOff); err != nil {
		t.Fatal(err)
	}
	if got := app.Session().KeySound; got != "" {
		t.Fatalf("session keySound when Off = %q, want empty", got)
	}
}

func TestKeySoundDoesNotWaitForSoundBank(t *testing.T) {
	e := &keySoundEngine{}
	soundBanksMu.Lock()
	defer func() {
		e.generation.Add(1)
		soundBanksMu.Unlock()
	}()
	done := make(chan struct{})
	go func() {
		e.play(keySoundCreamy, keyNormal)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("typing waited for the sound bank")
	}
}
