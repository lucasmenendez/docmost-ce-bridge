package config

import (
	"os"
	"path/filepath"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func baseEnv() map[string]string {
	return map[string]string{
		"DOCMOST_URL":      "http://docmost:3000",
		"DOCMOST_EMAIL":    "automation@example.com",
		"DOCMOST_PASSWORD": "secret",
		"BRIDGE_TOKEN":     "test-token",
	}
}

func TestLoadSimpleToken(t *testing.T) {
	cfg, err := LoadFrom(env(baseEnv()))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if len(cfg.Tokens) != 1 {
		t.Fatalf("tokens = %d, want 1", len(cfg.Tokens))
	}
	tok := cfg.Tokens[0]
	if tok.ID != "default" || !tok.AllSpaces {
		t.Fatalf("unexpected token: %+v", tok)
	}
	if len(tok.Scopes) != 2 || tok.Scopes[0] != "read" || tok.Scopes[1] != "pages:write" {
		t.Fatalf("scopes = %v", tok.Scopes)
	}
	if len(tok.SHA256) != 64 {
		t.Fatalf("sha256 length = %d", len(tok.SHA256))
	}
}

func TestLoadMaxAttachmentBytes(t *testing.T) {
	cfg, err := LoadFrom(env(baseEnv()))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.MaxAttachmentBytes != DefaultMaxAttachmentBytes {
		t.Fatalf("max attachment bytes = %d, want %d", cfg.MaxAttachmentBytes, DefaultMaxAttachmentBytes)
	}

	e := baseEnv()
	e["BRIDGE_MAX_ATTACHMENT_BYTES"] = "4096"
	cfg, err = LoadFrom(env(e))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.MaxAttachmentBytes != 4096 {
		t.Fatalf("max attachment bytes = %d, want 4096", cfg.MaxAttachmentBytes)
	}

	e = baseEnv()
	e["BRIDGE_MAX_ATTACHMENT_BYTES"] = "0"
	if _, err := LoadFrom(env(e)); err == nil {
		t.Fatal("expected error for non-positive attachment limit")
	}
}

func TestLoadMaxUploadBytes(t *testing.T) {
	cfg, err := LoadFrom(env(baseEnv()))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.MaxUploadBytes != DefaultMaxUploadBytes {
		t.Fatalf("max upload bytes = %d, want %d", cfg.MaxUploadBytes, DefaultMaxUploadBytes)
	}

	e := baseEnv()
	e["BRIDGE_MAX_UPLOAD_BYTES"] = "4096"
	cfg, err = LoadFrom(env(e))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.MaxUploadBytes != 4096 {
		t.Fatalf("max upload bytes = %d, want 4096", cfg.MaxUploadBytes)
	}

	for _, raw := range []string{"0", "-1"} {
		e = baseEnv()
		e["BRIDGE_MAX_UPLOAD_BYTES"] = raw
		if _, err := LoadFrom(env(e)); err == nil {
			t.Fatalf("expected error for max upload bytes %q", raw)
		}
	}
}

func TestLoadReadOnlyToken(t *testing.T) {
	e := baseEnv()
	e["BRIDGE_READ_ONLY"] = "true"
	cfg, err := LoadFrom(env(e))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if got := cfg.Tokens[0].Scopes; len(got) != 1 || got[0] != "read" {
		t.Fatalf("scopes = %v, want [read]", got)
	}
}

func TestLoadAllowedSpaces(t *testing.T) {
	e := baseEnv()
	e["BRIDGE_ALLOWED_SPACES"] = "a, b"
	cfg, err := LoadFrom(env(e))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.Tokens[0].AllSpaces {
		t.Fatal("AllSpaces = true, want false")
	}
	if len(cfg.Tokens[0].AllowedSpaces) != 2 {
		t.Fatalf("allowed spaces = %v", cfg.Tokens[0].AllowedSpaces)
	}
}

func TestLoadRequiresExactlyOneAuthSource(t *testing.T) {
	e := baseEnv()
	e["BRIDGE_TOKEN_FILE"] = "/tmp/token"
	if _, err := LoadFrom(env(e)); err == nil {
		t.Fatal("expected error for two auth sources")
	}

	e = baseEnv()
	delete(e, "BRIDGE_TOKEN")
	if _, err := LoadFrom(env(e)); err == nil {
		t.Fatal("expected error for no auth source")
	}
}

func TestLoadValidatesURL(t *testing.T) {
	for _, raw := range []string{
		"ftp://docmost:3000",
		"http://user:pass@docmost:3000",
		"http://docmost:3000/?x=1",
	} {
		e := baseEnv()
		e["DOCMOST_URL"] = raw
		if _, err := LoadFrom(env(e)); err == nil {
			t.Fatalf("expected error for %q", raw)
		}
	}
}

func TestLoadAuthFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	content := `{"tokens":[{"id":"a","token_sha256":"` + hex64 + `","scopes":["read"],"allowed_spaces":["s1"]}]}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	e := baseEnv()
	delete(e, "BRIDGE_TOKEN")
	e["BRIDGE_AUTH_FILE"] = path
	cfg, err := LoadFrom(env(e))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if len(cfg.Tokens) != 1 || cfg.Tokens[0].ID != "a" {
		t.Fatalf("unexpected tokens: %+v", cfg.Tokens)
	}
}

func TestLoadAuthFileRejectsUnsafeAllowlist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	content := `{"tokens":[{"id":"a","token_sha256":"` + hex64 + `","scopes":["read"]}]}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	e := baseEnv()
	delete(e, "BRIDGE_TOKEN")
	e["BRIDGE_AUTH_FILE"] = path
	if _, err := LoadFrom(env(e)); err == nil {
		t.Fatal("expected error for empty allowlist without all_spaces")
	}
}

func TestLoadPasswordFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "password")
	if err := os.WriteFile(path, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := baseEnv()
	delete(e, "DOCMOST_PASSWORD")
	e["DOCMOST_PASSWORD_FILE"] = path
	cfg, err := LoadFrom(env(e))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.DocmostPassword != "from-file" {
		t.Fatalf("password = %q", cfg.DocmostPassword)
	}
}

func TestValidateRejectsUnknownScope(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	content := `{"tokens":[{"id":"a","token_sha256":"` + hex64 + `","scopes":["root"],"all_spaces":true}]}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	e := baseEnv()
	delete(e, "BRIDGE_TOKEN")
	e["BRIDGE_AUTH_FILE"] = path
	if _, err := LoadFrom(env(e)); err == nil {
		t.Fatal("expected unknown scope error")
	}
}

const hex64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
