package depthcapture

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"

	"infinite-canvas/backend/internal/depthruntime"
	"infinite-canvas/backend/internal/model"
)

func (s *Service) resolveRuntime(ctx context.Context, task *model.Task, platform, variant string) (python string, toolDir string, modelRuntime string, err error) {
	python = strings.TrimSpace(s.getenv(pythonEnv))
	toolDir = strings.TrimSpace(s.getenv(toolDirEnv))
	modelRuntime = strings.TrimSpace(s.getenv(runtimeEnv))
	if python != "" && toolDir != "" && modelRuntime != "" {
		if s.stat(python) == nil {
			return python, toolDir, modelRuntime, nil
		}
	}
	options, optionsErr := s.componentOptions(platform, variant)
	if optionsErr != nil {
		return "", "", "", optionsErr
	}
	options.Offline = true
	installation, ensureErr := s.ensure(ctx, options)
	if ensureErr != nil {
		if variant == "cpu" && ensureErr == depthruntime.ErrNotInstalled {
			return "", "", "", errors.New("当前需要 CPU 深度捕捉组件，请在存储设置中确认下载后重试")
		}
		return "", "", "", ensureErr
	}
	return installation.Python, installation.ToolDir, installation.ModelRuntime, nil
}

func (s *Service) componentOptions(platform, variant string) (depthruntime.EnsureOptions, error) {
	manifestURL := strings.TrimSpace(s.getenv(manifestEnv))
	var mirrors []string
	if manifestURL == "" {
		manifestURL = defaultManifestURL
		name := "depth-runtime-manifest.json"
		if platform == "windows-amd64" {
			manifestURL = defaultWindowsManifestURL
			name = "depth-runtime-manifest.v2.json"
		}
		if componentGHBase != "" {
			mirrors = []string{componentGHBase + name}
		}
	}
	var publicKey ed25519.PublicKey
	var fallback *depthruntime.Manifest
	if platform == "windows-amd64" {
		decoded, err := base64.StdEncoding.DecodeString(s.windowsKey)
		if err != nil || len(decoded) != ed25519.PublicKeySize {
			return depthruntime.EnsureOptions{}, ErrWindowsKey
		}
		publicKey = decoded
	} else {
		fallback = defaultFallbackManifest()
	}
	return depthruntime.EnsureOptions{
		ManifestURL:      manifestURL,
		ManifestMirrors:  mirrors,
		DataDir:          s.dataDir,
		Platform:         platform,
		Variant:          variant,
		TrustedPublicKey: publicKey,
		FallbackManifest: fallback,
	}, nil
}

func defaultFallbackManifest() *depthruntime.Manifest {
	return nil
}

func componentSources(name, original string) []string {
	if componentR2Base == "" {
		if original == "" {
			return nil
		}
		return []string{original}
	}
	return []string{componentR2Base + name, original}
}
