package updates

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// File is one file of an export, read into memory with what the manifest
// and the store need of it. An update is a few MB (the Hermes bundle is
// about 4 MB, the pictures and fonts a few hundred KB), so holding it in
// memory for one publish is fine.
type File struct {
	// Key is how the bundle refers to the asset: the MD5 that Metro gave it
	// (its file name in assets/). expo-updates also skips downloading an
	// asset whose key the app already has built in.
	Key string
	// Hash is the SHA-256 in base64url, without padding: the manifest's
	// "hash" and the asset's address.
	Hash        string
	ContentType string
	// Ext is the extension with its dot (".png"); empty for the bundle.
	Ext  string
	Body []byte
}

// Export is one platform's part of an `npx expo export` folder.
type Export struct {
	Platform string
	Bundle   File
	Assets   []File
}

// exportMetadata is dist/metadata.json as Expo CLI writes it (version 0).
type exportMetadata struct {
	Version      int    `json:"version"`
	Bundler      string `json:"bundler"`
	FileMetadata map[string]struct {
		Bundle string `json:"bundle"`
		Assets []struct {
			Path string `json:"path"`
			Ext  string `json:"ext"`
		} `json:"assets"`
	} `json:"fileMetadata"`
}

// ReadExport reads platform's bundle and assets from an export folder. It
// takes only the files metadata.json lists, so the source map (and any
// other platform's files) never reach phones. Every path must stay inside
// dir.
func ReadExport(dir, platform string) (*Export, error) {
	if !ValidPlatform(platform) {
		return nil, fmt.Errorf("platform %q: ios or android", platform)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
	if err != nil {
		return nil, fmt.Errorf("not an `npx expo export` folder: %w", err)
	}
	var meta exportMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("metadata.json: %w", err)
	}
	if meta.Version != 0 {
		return nil, fmt.Errorf("metadata.json is version %d; this reads version 0 (Expo CLI's export)", meta.Version)
	}
	fm, ok := meta.FileMetadata[platform]
	if !ok || fm.Bundle == "" {
		return nil, fmt.Errorf("the export has no %s bundle: export with --platform %s", platform, platform)
	}
	bundle, err := readFile(dir, fm.Bundle, "")
	if err != nil {
		return nil, err
	}
	// The launch asset's type is fixed by the protocol's own example and by
	// EAS: it is JavaScript (or Hermes bytecode, which the client treats
	// the same), whatever the file's extension (.hbc) says.
	bundle.ContentType = "application/javascript"
	bundle.Key = keyOf(fm.Bundle, bundle.Body)
	ex := &Export{Platform: platform, Bundle: bundle}
	seen := map[string]bool{}
	for _, a := range fm.Assets {
		if a.Ext == "" {
			// The iOS client requires an extension for every asset.
			return nil, fmt.Errorf("asset %s has no extension in metadata.json", a.Path)
		}
		f, err := readFile(dir, a.Path, "."+strings.TrimPrefix(a.Ext, "."))
		if err != nil {
			return nil, err
		}
		f.Key = keyOf(a.Path, f.Body)
		if seen[f.Key] {
			continue // the same picture listed twice is one asset
		}
		seen[f.Key] = true
		ex.Assets = append(ex.Assets, f)
	}
	return ex, nil
}

// keyOf is the asset key: Metro names asset files by their MD5, and that
// name is what the bundle's asset registry looks up. The bundle's own key
// is only a name; the MD5 of its bytes keeps it unique per build, as EAS
// does.
func keyOf(rel string, body []byte) string {
	if name := path.Base(rel); len(name) == 32 && isHex(name) {
		return name
	}
	sum := md5.Sum(body)
	return hex.EncodeToString(sum[:])
}

func isHex(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil
}

// readFile reads one listed file, refusing a path that leaves dir.
func readFile(dir, rel, ext string) (File, error) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return File{}, fmt.Errorf("metadata.json names %q, outside the export", rel)
	}
	body, err := os.ReadFile(filepath.Join(dir, clean))
	if err != nil {
		return File{}, err
	}
	if len(body) == 0 {
		return File{}, errors.New(rel + " is empty")
	}
	return File{Hash: HashOf(body), ContentType: contentTypeOf(ext), Ext: ext, Body: body}, nil
}

// HashOf is the protocol's asset hash: base64url SHA-256 without padding
// (UpdatesUtils.toBase64Url on Android: URL_SAFE | NO_PADDING).
func HashOf(body []byte) string {
	sum := sha256.Sum256(body)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// contentTypeOf names an asset's MIME type from its extension. The few an
// app has that Go's table may lack (fonts, depending on the system's mime
// files) are listed; any other unknown extension is octet-stream, which is
// what HTTP says an unknown type is (the client stores it by key and
// extension, never by type).
func contentTypeOf(ext string) string {
	known := map[string]string{
		".ttf": "font/ttf", ".otf": "font/otf", ".woff": "font/woff", ".woff2": "font/woff2",
		".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
		".webp": "image/webp", ".svg": "image/svg+xml", ".json": "application/json",
		".mp4": "video/mp4", ".mp3": "audio/mpeg", ".wav": "audio/wav",
	}
	if t, ok := known[strings.ToLower(ext)]; ok {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}
