package images

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMacConfirmationLifetime(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, confirmationDir)
	path := filepath.Join(dir, string(userConfirmation))
	start := func(want Confirmation) *Session {
		t.Helper()
		s := new(Session)
		if err := s.LoadConfirmation(); err != nil || s.Confirmation() != want {
			t.Fatalf("got %v, want %v on restart: %v", s.Confirmation(), want, err)
		}
		return s
	}
	s := start(AskEveryTime)
	if err := s.SetConfirmation(SkipThisRun); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatal("temporary mode created preferences")
	}
	for _, next := range []Confirmation{SkipThisRun, AskEveryTime} {
		s = start(AskEveryTime)
		for range 2 {
			if err := s.SetConfirmation(SkipAlways); err != nil {
				t.Fatal(err)
			}
		}
		for name, want := range map[string]os.FileMode{dir: os.ModeDir | 0700, path: 0600} {
			if fi, err := os.Lstat(name); err != nil || fi.Mode() != want {
				t.Fatalf("unexpected permissions on %s: %v, %v", name, fi, err)
			}
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != confirmationValue {
			t.Fatal("expected only the explicit opt-in marker")
		}
		s = start(SkipAlways)
		if err := s.SetConfirmation(next); err != nil || s.Confirmation() != next {
			t.Fatalf("cannot revoke consent: %v", err)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("retained persistent consent")
		}
	}
	start(AskEveryTime)
}

func TestMacConfirmationRejectsInvalidRecords(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := new(Session)
	if err := s.SetConfirmation(SkipAlways); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", "1", "true", confirmationValue[:len(confirmationValue)-1], confirmationValue + "\x00"} {
		if err := os.WriteFile(filepath.Join(home, confirmationDir, string(userConfirmation)), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.LoadConfirmation(); err == nil || s.Confirmation() != AskEveryTime {
			t.Fatalf("accepted malformed record %q", raw)
		}
	}
}

func TestMacConfirmationRejectsUnsafePaths(t *testing.T) {
	for _, kind := range []string{"directory permissions", "file permissions", "directory symlink", "file symlink", "hard link"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			s := new(Session)
			if err := s.SetConfirmation(SkipAlways); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(home, confirmationDir)
			path := filepath.Join(dir, string(userConfirmation))
			original := filepath.Join(home, "original")
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			switch kind {
			case "directory permissions":
				check(os.Chmod(dir, 0755))
			case "file permissions":
				check(os.Chmod(path, 0644))
			case "directory symlink":
				check(os.Rename(dir, original))
				check(os.Symlink(original, dir))
			case "file symlink":
				check(os.Rename(path, original))
				check(os.Symlink(original, path))
			case "hard link":
				check(os.Link(path, original))
			}
			if err := s.LoadConfirmation(); err == nil || s.Confirmation() != AskEveryTime {
				t.Fatal("unsafe path accepted as consent")
			}
			for _, mode := range []Confirmation{SkipAlways, SkipThisRun, AskEveryTime} {
				if err := s.SetConfirmation(mode); err == nil || s.Confirmation() != AskEveryTime {
					t.Fatal("unsafe write did not fall back to confirmation")
				}
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != confirmationValue {
				t.Fatal("unsafe path modified")
			}
		})
	}
}

func TestLegacyOptInDoesNotAuthorizeNewProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, confirmationDir)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skip-image-confirmation"), []byte("skip-image-confirmation=1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var s Session
	if s.LoadConfirmation() != nil || s.Confirmation() != AskEveryTime {
		t.Fatal("previous consent must not cover a new billing provider")
	}
}
