package scriptsdist

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/adrg/xdg"
)

const (
	AllowedRepoUser  = "mrbluehi"
	AllowedRepoName  = "evil-ai-filediver"
	AllowedRepoSlug  = AllowedRepoUser + "/" + AllowedRepoName
	ManifestFilename = "evil_ai_scripts_dist.json"
	RequiredFeature  = "cy_trim_material_loader"
)

var (
	cyTrimModuleSignature = []byte("cy_trim_material_loader")
	cyTrimClassSignature  = []byte("CyTrimMaterialLoader")
)

type Manifest struct {
	Repo     string   `json:"repo"`
	Variant  string   `json:"variant"`
	Version  string   `json:"version,omitempty"`
	Features []string `json:"features"`
}

// WriteManifest writes evil_ai_scripts_dist.json into dir.
func WriteManifest(dir, version string) error {
	m := Manifest{
		Repo:     AllowedRepoSlug,
		Variant:  AllowedRepoName,
		Version:  version,
		Features: []string{RequiredFeature},
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ManifestFilename), append(b, '\n'), 0644)
}

// ValidateReleaseURL verifies that rawURL is a GitHub release asset download URL
// belonging strictly to mrbluehi/evil-ai-filediver.
func ValidateReleaseURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid scripts_dist download URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") || !strings.EqualFold(u.Host, "github.com") {
		return fmt.Errorf("scripts_dist download URL %q must use https://github.com/%s", rawURL, AllowedRepoSlug)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	// Expected: <user>/<repo>/releases/download/<tag>/<asset>
	if len(parts) != 6 ||
		!strings.EqualFold(parts[0], AllowedRepoUser) ||
		!strings.EqualFold(parts[1], AllowedRepoName) ||
		parts[2] != "releases" ||
		parts[3] != "download" ||
		parts[4] == "" ||
		parts[5] == "" {
		return fmt.Errorf("scripts_dist download URL %q is not from %s releases", rawURL, AllowedRepoSlug)
	}
	return nil
}

// ImporterExecutablePath returns the expected path to hd2_accurate_blender_importer inside dir.
func ImporterExecutablePath(dir string) string {
	exeName := "hd2_accurate_blender_importer"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	return filepath.Join(dir, "hd2_accurate_blender_importer", exeName)
}

// ValidateScriptsDistDir verifies that dir contains hd2_accurate_blender_importer
// AND that it is our modified mrbluehi/evil-ai-filediver build (rejecting unmodified upstream scripts_dist).
func ValidateScriptsDistDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("scripts_dist directory is empty")
	}
	exePath := ImporterExecutablePath(dir)
	info, err := os.Stat(exePath)
	if err != nil {
		return fmt.Errorf("scripts_dist missing blender importer executable (%s): %w", exePath, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("scripts_dist blender importer path is not a regular file: %s", exePath)
	}

	manifestPath := filepath.Join(dir, ManifestFilename)
	if manifestBytes, err := os.ReadFile(manifestPath); err == nil {
		manifestBytes = bytes.TrimPrefix(manifestBytes, []byte{0xEF, 0xBB, 0xBF})
		var m Manifest
		if err := json.Unmarshal(manifestBytes, &m); err != nil {
			return fmt.Errorf("invalid %s: %w", ManifestFilename, err)
		}
		if !strings.EqualFold(m.Repo, AllowedRepoSlug) || m.Variant != AllowedRepoName {
			return fmt.Errorf("scripts_dist manifest repo/variant (%s/%s) is not %s", m.Repo, m.Variant, AllowedRepoSlug)
		}
		if !slices.Contains(m.Features, RequiredFeature) {
			return fmt.Errorf("scripts_dist manifest missing required feature %q", RequiredFeature)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("reading %s: %w", ManifestFilename, err)
	}

	exeBytes, err := os.ReadFile(exePath)
	if err != nil {
		return fmt.Errorf("reading blender importer executable %s: %w", exePath, err)
	}
	if !bytes.Contains(exeBytes, cyTrimModuleSignature) && !bytes.Contains(exeBytes, cyTrimClassSignature) {
		return fmt.Errorf("installed scripts_dist is not a modified %s build (unmodified upstream scripts_dist is not supported)", AllowedRepoSlug)
	}
	return nil
}

// FindValidatedScriptsDist searches candidate directories (extraDirs, ./scripts_dist,
// <exe_dir>/scripts_dist, and the GUI xdg data dir) and returns the first valid
// modified mrbluehi/evil-ai-filediver scripts_dist directory and importer executable path.
func FindValidatedScriptsDist(extraDirs ...string) (dir, exePath, rejectedReason string, ok bool) {
	candidates := make([]string, 0, len(extraDirs)+4)
	seen := make(map[string]struct{})
	addCandidate := func(d string) {
		if strings.TrimSpace(d) == "" {
			return
		}
		abs, err := filepath.Abs(d)
		if err != nil {
			abs = filepath.Clean(d)
		}
		key := strings.ToLower(abs)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		candidates = append(candidates, abs)
	}

	for _, d := range extraDirs {
		addCandidate(d)
	}
	addCandidate("scripts_dist")
	if selfExe, err := os.Executable(); err == nil {
		addCandidate(filepath.Join(filepath.Dir(selfExe), "scripts_dist"))
	}
	addCandidate(filepath.Join(xdg.DataHome, "filediver", "filediver-scripts"))

	for _, cand := range candidates {
		if err := ValidateScriptsDistDir(cand); err == nil {
			return cand, ImporterExecutablePath(cand), "", true
		} else if _, statErr := os.Stat(ImporterExecutablePath(cand)); statErr == nil && rejectedReason == "" {
			rejectedReason = fmt.Sprintf("%s: %v", cand, err)
		}
	}
	return "", "", rejectedReason, false
}
