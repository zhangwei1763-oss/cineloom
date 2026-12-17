package desktopupdate

import (
	"crypto/ed25519"
	"os"
)

// VerifyRelease exercises the client verifier and extraction policy before publication.
func VerifyRelease(raw []byte, key ed25519.PublicKey, platform, archive string) error {
	p, _, err := verifyEnvelope(raw, key)
	if err != nil {
		return err
	}
	artifact, err := platformArtifact(p, platform)
	if err != nil {
		return err
	}
	if err = verifyDownloadedFile(archive, artifact); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "cineloom-verify-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = extractSecureZip(archive, dir, defaultExtractLimits()); err != nil {
		return err
	}
	return validateExtractedLayout(dir, platform)
}
