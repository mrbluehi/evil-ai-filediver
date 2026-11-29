package scriptsdist

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateReleaseURL(t *testing.T) {
	valid := []string{
		"https://github.com/mrbluehi/evil-ai-filediver/releases/download/v0.7.68-evilai.1/scripts-dist-windows.zip",
		"https://github.com/MRBLUEHI/evil-ai-filediver/releases/download/v0.7.67-evilai.3/scripts-dist-linux.tar.xz",
	}
	for _, u := range valid {
		if err := ValidateReleaseURL(u); err != nil {
			t.Fatalf("expected valid URL %q, got error: %v", u, err)
		}
	}

	invalid := []string{
		"",
		"https://github.com/xypwn/filediver/releases/download/v0.7.68/scripts-dist-windows.zip",
		"https://github.com/mrbluehi/evil-ai-filediver/releases/latest/download/scripts-dist-windows.zip",
		"http://github.com/mrbluehi/evil-ai-filediver/releases/download/v0.7.68/scripts-dist-windows.zip",
		"https://example.com/mrbluehi/evil-ai-filediver/releases/download/v0.7.68/scripts-dist-windows.zip",
	}
	for _, u := range invalid {
		if err := ValidateReleaseURL(u); err == nil {
			t.Fatalf("expected error for invalid URL %q, got nil", u)
		}
	}
}

func TestValidateScriptsDistDir(t *testing.T) {
	tmp := t.TempDir()

	// Unmodified upstream-like binary (no CyTrim signature) must fail.
	upstreamDir := filepath.Join(tmp, "upstream")
	upstreamExe := ImporterExecutablePath(upstreamDir)
	if err := os.MkdirAll(filepath.Dir(upstreamExe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(upstreamExe, []byte("MZ...ArmorMaterialLoader..."), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ValidateScriptsDistDir(upstreamDir); err == nil {
		t.Fatalf("expected upstream scripts_dist without CyTrimMaterialLoader to be rejected")
	}

	// Modified fork binary (with CyTrim signature, even without manifest for legacy evilai releases) must pass.
	forkDir := filepath.Join(tmp, "fork")
	forkExe := ImporterExecutablePath(forkDir)
	if err := os.MkdirAll(filepath.Dir(forkExe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(forkExe, []byte("MZ...CyTrimMaterialLoader..."), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ValidateScriptsDistDir(forkDir); err != nil {
		t.Fatalf("expected fork scripts_dist to pass, got: %v", err)
	}

	// Manifest with wrong repo must fail even if binary has signature.
	badManifestDir := filepath.Join(tmp, "bad-manifest")
	badManifestExe := ImporterExecutablePath(badManifestDir)
	if err := os.MkdirAll(filepath.Dir(badManifestExe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badManifestExe, []byte("MZ...CyTrimMaterialLoader..."), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badManifestDir, ManifestFilename), []byte(`{"repo":"xypwn/filediver","variant":"filediver","features":["cy_trim_material_loader"]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateScriptsDistDir(badManifestDir); err == nil {
		t.Fatalf("expected wrong-repo manifest to be rejected")
	}

	// Valid manifest + valid binary must pass.
	if err := WriteManifest(forkDir, "v0.7.68-evilai.1"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateScriptsDistDir(forkDir); err != nil {
		t.Fatalf("expected fork scripts_dist with manifest to pass, got: %v", err)
	}
}
