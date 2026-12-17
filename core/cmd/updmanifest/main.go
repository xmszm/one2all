// Command updmanifest signs a release asset manifest with the Ed25519 update key.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"one2all/core/distribution"
)

func parseNotes(changelog, tag string) (string, error) {
	data, err := os.ReadFile(changelog)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	prefix := "## " + tag
	in := false
	var out []string
	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			if in {
				break
			}
			if line == prefix || strings.HasPrefix(line, prefix+" ") || strings.HasPrefix(line, prefix+"\t") {
				in = true
			}
			continue
		}
		if in {
			out = append(out, line)
		}
	}
	if !in {
		return "", fmt.Errorf("%s: no section for %s", changelog, tag)
	}
	notes := strings.TrimSpace(strings.Join(out, "\n"))
	if notes == "" {
		return "", fmt.Errorf("%s: empty section for %s", changelog, tag)
	}
	return notes, nil
}

func sign() error {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	dir := fs.String("dir", "", "release asset directory")
	tag := fs.String("tag", "", "release tag, e.g. v0.8.9")
	changelog := fs.String("changelog", "CHANGELOG.md", "changelog file")
	if err := fs.Parse(os.Args[2:]); err != nil {
		return err
	}
	if *dir == "" || *tag == "" || !strings.HasPrefix(*tag, "v") {
		return errors.New("sign needs -dir and -tag vX.Y.Z")
	}
	encoded := strings.TrimSpace(os.Getenv("ONE2ALL_UPDATE_PRIVATE_KEY"))
	if encoded == "" {
		return errors.New("ONE2ALL_UPDATE_PRIVATE_KEY is required")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) != ed25519.SeedSize {
		return errors.New("ONE2ALL_UPDATE_PRIVATE_KEY must be base64 of a 32-byte Ed25519 seed")
	}
	key := ed25519.NewKeyFromSeed(raw)
	notes, err := parseNotes(*changelog, *tag)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(*dir)
	if err != nil {
		return err
	}
	var assets []distribution.ManifestAsset
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == distribution.UpdateManifestName || entry.Name() == distribution.UpdateSignatureName {
			continue
		}
		path := filepath.Join(*dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		assets = append(assets, distribution.ManifestAsset{Name: entry.Name(), Size: int64(len(data)), Digest: hex.EncodeToString(sum[:])})
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].Name < assets[j].Name })
	if len(assets) == 0 {
		return errors.New("no release assets found")
	}
	manifest := distribution.Manifest{Tag: *tag, Prerelease: false, Notes: notes, Assets: assets}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	sig := ed25519.Sign(key, body)
	if _, err := distribution.VerifyManifest(body, []byte(base64.StdEncoding.EncodeToString(sig)+"\n")); err != nil {
		return fmt.Errorf("generated manifest does not verify: %w", err)
	}
	if err := os.WriteFile(filepath.Join(*dir, distribution.UpdateManifestName), body, 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*dir, distribution.UpdateSignatureName), []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0644); err != nil {
		return err
	}
	fmt.Printf("signed %s with %d assets\n", *tag, len(assets))
	return nil
}

func keygen() error {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	fmt.Printf("ONE2ALL_UPDATE_PRIVATE_KEY=%s\n", base64.StdEncoding.EncodeToString(priv.Seed()))
	fmt.Printf("publicKey=%s\n", base64.StdEncoding.EncodeToString(pub))
	return nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: updmanifest keygen | sign -dir <dir> -tag <vX.Y.Z> [-changelog CHANGELOG.md]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = keygen()
	case "sign":
		err = sign()
	default:
		err = errors.New("unknown command")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "updmanifest:", err)
		os.Exit(1)
	}
}
