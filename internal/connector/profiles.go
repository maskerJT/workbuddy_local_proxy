package connector

import (
	"os"
	"path/filepath"
)

// Profile restricts configuration writes to the two supported user directories.
// Neither an unknown nor a combined profile can be used as a write target.
type Profile uint8

const (
	Unknown  Profile = 0
	Standard Profile = 1
	AI       Profile = 2
	Both             = Standard | AI
)

func (p Profile) directory() string {
	switch p {
	case Standard:
		return ".workbuddy"
	case AI:
		return ".workbuddy-ai"
	}
	return ""
}

func (p Profile) RelativePath() string {
	if name := p.directory(); name != "" {
		return filepath.Join(name, file)
	}
	return ""
}

// Detect checks the profile directories, including ones without mcp.json.
// v0.4.0 may have created a valid .workbuddy entry for a WorkBuddy AI user.
// A file in one directory therefore cannot establish which profile is active.
func Detect(home string) Profile {
	if !filepath.IsAbs(home) || filepath.Clean(home) != home {
		return Unknown
	}
	base, err := os.Lstat(home)
	if err != nil || !base.IsDir() || linked(base) {
		return Unknown
	}
	var found Profile
	for _, p := range []Profile{Standard, AI} {
		info, err := os.Lstat(filepath.Join(home, p.directory()))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() || linked(info) {
			return Unknown
		}
		found |= p
	}
	return found
}
