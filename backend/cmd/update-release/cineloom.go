package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	du "infinite-canvas/backend/internal/desktopupdate"
)

// Arguments: platform input output-dir version commit notes-file
func publishCineLoom(args []string) error {
	if len(args) != 6 {
		return fmt.Errorf("expected platform input output-dir version commit notes-file")
	}
	platform, input, out, version, commit := args[0], args[1], args[2], args[3], args[4]
	if err := validatePlatform(platform); err != nil {
		return err
	}
	if !regexp.MustCompile(`^v[0-9]+[.][0-9]+[.][0-9]+(-beta[.][1-9][0-9]*)?$`).MatchString(version) || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(commit) {
		return fmt.Errorf("expected stable version and full commit SHA")
	}
	priv, err := loadPrivateKey("")
	if err != nil {
		return err
	}
	pub, err := loadPublicKey("", "")
	if err != nil {
		return err
	}
	if !derivedPublicEquals(priv, pub) {
		return fmt.Errorf("signing key mismatch")
	}
	notes, err := os.ReadFile(args[5])
	if err != nil {
		return err
	}
	if err = os.MkdirAll(out, 0755); err != nil {
		return err
	}
	name := "CineLoom-" + platform + "-" + version + "-" + commit[:12] + ".zip"
	archive := filepath.Join(out, name)
	if err = packageBundle(platform, input, archive); err != nil {
		return err
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	f.Close()
	if err != nil {
		return err
	}
	a := du.PlatformArtifact{URL: "https://github.com/zhangwei1763-oss/cineloom/releases/download/" + du.UpdateTag(platform, version) + "/" + name, Size: n, SHA256: fmt.Sprintf("%x", h.Sum(nil))}
	payload := du.Payload{Schema: 1, Commit: commit, Version: version, Notes: strings.TrimSpace(string(notes)), Platforms: map[string]du.PlatformArtifact{platform: a}}
	if du.IsBeta(version) {
		payload.Channel = "beta"
	}
	raw, err := du.SignEnvelope(priv, payload)
	if err != nil {
		return err
	}
	if err = du.VerifyRelease(raw, pub, platform, archive); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "desktop-update.json"), raw, 0644)
}

func verifyCineLoom(args []string) error {
	if len(args) != 4 {
		return fmt.Errorf("expected public-key envelope platform archive")
	}
	pub, err := loadPublicKey(args[0], "")
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(args[1])
	if err != nil {
		return err
	}
	return du.VerifyRelease(raw, pub, args[2], args[3])
}
