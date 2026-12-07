// Package suiteplan is the credential-free, versioned contract between the
// hosted catalog and the operator CLI. It does not import database migrations
// or the cabinet installer.
package suiteplan

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/KdotIV/NostalgiaCade/internal/drive"
	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/KdotIV/NostalgiaCade/internal/gamemetadata"
	"github.com/google/uuid"
)

const Version = 1
const MaxPlanBytes = 3 * 1024 * 1024
const signatureDomain = "ncade-suite-plan-v1\n"
const maxBytes = 128 * 1024 * 1024 * 1024

var identifier = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Plan struct {
	Version        int                  `json:"version"`
	ReleaseID      string               `json:"releaseId"`
	SuiteID        string               `json:"suiteId"`
	Name           string               `json:"name"`
	GenreID        string               `json:"genreId"`
	ReleaseVersion int                  `json:"releaseVersion"`
	Games          []Game               `json:"games"`
	Emulators      []emucatalog.Package `json:"emulators"`
	Prerequisites  []Prerequisite       `json:"prerequisites"`
}

type Game struct {
	ID                string               `json:"id"`
	EditionID         string               `json:"editionId"`
	Title             string               `json:"title"`
	EmulatorID        string               `json:"emulatorId"`
	EmulatorReleaseID string               `json:"emulatorReleaseId"`
	Metadata          gamemetadata.Details `json:"metadata"`
	Source            Source               `json:"source"`
}

// Source contains stable content identity, never an operator key, download
// ticket or cabinet-local path. An import can have no known content fingerprint;
// the operator must then select and validate a supported local game image.
type Source struct {
	Kind           string `json:"kind"`
	ArtifactID     string `json:"artifactId,omitempty"`
	ProviderFileID string `json:"providerFileId,omitempty"`
	URL            string `json:"url,omitempty"`
	Filename       string `json:"filename,omitempty"`
	Format         string `json:"format,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	Bytes          int64  `json:"bytes,omitempty"`
	InstalledBytes int64  `json:"installedBytes,omitempty"`
	Reference      bool   `json:"reference,omitempty"`
}

type Prerequisite struct {
	Emulator     string `json:"emulator"`
	Kind         string `json:"kind"`
	RelativePath string `json:"relativePath"`
	GuideURL     string `json:"guideUrl"`
	Note         string `json:"note"`
}

type Envelope struct {
	Plan      Plan   `json:"plan"`
	SHA256    string `json:"sha256"`
	PublicKey string `json:"publicKey"`
	Signature string `json:"signature"`
}

type Summary struct {
	ReleaseID   string `json:"releaseId"`
	Name        string `json:"name"`
	GenreID     string `json:"genreId"`
	Version     int    `json:"version"`
	GameCount   int    `json:"gameCount"`
	ImportCount int    `json:"importCount"`
}

func validID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id.String() == s && id != uuid.Nil
}
func text(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0
}
func https(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 4096 && u.Scheme == "https" && u.Hostname() != "" && strings.Contains(u.Hostname(), ".") && net.ParseIP(u.Hostname()) == nil && u.Port() == "" && u.User == nil && u.Fragment == "" && strings.IndexFunc(raw, unicode.IsControl) < 0
}
func guideURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	u.Fragment = ""
	return len(raw) <= 4096 && strings.IndexFunc(raw, unicode.IsControl) < 0 && https(u.String())
}
func archive(format string) bool {
	return format == "zip" || format == "7z" || format == "rar" || format == "tgz"
}

func (p Plan) Validate() error {
	if p.Version != Version || !validID(p.ReleaseID) || !validID(p.SuiteID) || !text(p.Name, 200) || !identifier.MatchString(p.GenreID) || p.ReleaseVersion < 1 || len(p.Games) < 1 || len(p.Games) > 100 {
		return fmt.Errorf("invalid versioned suite identity or game count")
	}
	if err := (emucatalog.Catalog{Version: 1, Packages: p.Emulators}).Validate(); err != nil {
		return fmt.Errorf("invalid pinned emulator catalog: %w", err)
	}
	packages := map[string]bool{}
	for _, pkg := range p.Emulators {
		packages[pkg.Slug] = true
	}
	ids, editions, used, pins := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]string{}
	for _, g := range p.Games {
		if !identifier.MatchString(g.ID) || ids[g.ID] || !validID(g.EditionID) || editions[g.EditionID] || !text(g.Title, 200) || !packages[g.EmulatorID] || !validID(g.EmulatorReleaseID) {
			return fmt.Errorf("invalid or duplicate game identity or emulator pin")
		}
		if previous := pins[g.EmulatorID]; previous != "" && previous != g.EmulatorReleaseID {
			return fmt.Errorf("suite requires conflicting emulator releases")
		}
		ids[g.ID], editions[g.EditionID], used[g.EmulatorID], pins[g.EmulatorID] = true, true, true, g.EmulatorReleaseID
		if err := g.Metadata.Validate(); err != nil {
			return fmt.Errorf("invalid game metadata: %w", err)
		}
		if g.Metadata.EditionID != g.EditionID {
			return fmt.Errorf("game metadata differs from its pinned edition")
		}
		adapters := map[string]string{"ps1": "duckstation", "ps2": "pcsx2", "ps3": "rpcs3", "gamecube": "dolphin", "wii": "dolphin", "switch": "eden"}
		if adapters[g.Metadata.Platform] != g.EmulatorID {
			return fmt.Errorf("game platform differs from its pinned emulator")
		}
		if err := g.Source.validate(g.EmulatorID); err != nil {
			return err
		}
	}
	if len(used) != len(packages) {
		return fmt.Errorf("suite contains unrelated emulator packages")
	}
	seenSteps := map[string]bool{}
	if len(p.Prerequisites) > 100 {
		return fmt.Errorf("too many onboarding prerequisites")
	}
	for _, step := range p.Prerequisites {
		key := step.Emulator + "/" + step.Kind
		if !used[step.Emulator] || !identifier.MatchString(step.Kind) || seenSteps[key] || !emucatalog.SafeName(step.RelativePath) || !strings.HasPrefix(step.RelativePath, step.Emulator+"/") || !guideURL(step.GuideURL) || !text(step.Note, 4096) {
			return fmt.Errorf("invalid or duplicate suite prerequisite")
		}
		seenSteps[key] = true
	}
	return nil
}

func (s Source) validate(emulator string) error {
	if s.Kind != "ticket" && s.Kind != "https" && s.Kind != "import" {
		return fmt.Errorf("unsupported suite source kind")
	}
	if s.ArtifactID != "" && !validID(s.ArtifactID) {
		return fmt.Errorf("invalid pinned artifact identity")
	}
	if s.Kind != "import" && (s.ArtifactID == "" || s.Reference || emulator == "rpcs3") {
		return fmt.Errorf("download requires a supported self-contained game artifact")
	}
	if s.Kind == "https" {
		if !https(s.URL) {
			return fmt.Errorf("invalid authorized game URL")
		}
		u, _ := url.Parse(s.URL)
		if u.RawQuery != "" {
			return fmt.Errorf("stable game URLs must not contain query credentials or tickets")
		}
	} else if s.URL != "" {
		return fmt.Errorf("only direct HTTPS sources can contain a URL")
	}
	if s.Kind == "ticket" {
		if !drive.ValidID(s.ProviderFileID) {
			return fmt.Errorf("invalid pinned Drive file identity")
		}
	} else if s.ProviderFileID != "" {
		return fmt.Errorf("only ticket sources have a Drive file identity")
	}
	if s.Kind != "import" || s.SHA256 != "" || s.Bytes != 0 {
		if !digest.MatchString(s.SHA256) || s.Bytes <= 0 || s.Bytes > maxBytes || s.Filename == "" {
			return fmt.Errorf("invalid artifact integrity metadata")
		}
	}
	if s.InstalledBytes < 0 || s.InstalledBytes > maxBytes {
		return fmt.Errorf("invalid artifact installed size")
	}
	if s.Filename != "" {
		if !emucatalog.SafeName(s.Filename) || path.Base(s.Filename) != s.Filename {
			return fmt.Errorf("game filename must be a safe plain filename")
		}
		format := strings.TrimPrefix(strings.ToLower(path.Ext(s.Filename)), ".")
		if strings.HasSuffix(strings.ToLower(s.Filename), ".tar.gz") || format == "tagz" {
			format = "tgz"
		}
		if s.Format != format {
			return fmt.Errorf("artifact format differs from filename")
		}
		if archive(format) {
			if s.Reference || emulator == "rpcs3" {
				return fmt.Errorf("reference games cannot be archives")
			}
		} else if !emucatalog.SupportsGameImage(emulator, s.Filename) {
			return fmt.Errorf("unsupported game image")
		}
	} else if s.Format != "" || s.Kind != "import" {
		return fmt.Errorf("artifact filename is required")
	}
	if emulator == "rpcs3" && !s.Reference {
		return fmt.Errorf("RPCS3 requires an explicit local folder reference")
	}
	if s.Reference && emulator != "rpcs3" {
		return fmt.Errorf("folder references are supported only for RPCS3")
	}
	return nil
}

func Canonical(p Plan) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	if len(body) > MaxPlanBytes {
		return nil, fmt.Errorf("suite plan exceeds the supported size")
	}
	return body, nil
}

// Sign derives a dedicated Ed25519 key from the host's existing secret using a
// separate domain. Public keys travel with frozen releases so download-key
// rotation does not invalidate previously published plans. The first key is
// authenticated by the API's HTTPS origin, not an independent offline trust root.
func Sign(p Plan, signingKey string) (Envelope, error) {
	if len(signingKey) < 32 {
		return Envelope{}, fmt.Errorf("suite publication requires a configured signing key")
	}
	body, err := Canonical(p)
	if err != nil {
		return Envelope{}, err
	}
	seed := sha256.Sum256([]byte("ncade-suite-signing-key-v1\x00" + signingKey))
	private := ed25519.NewKeyFromSeed(seed[:])
	hash := sha256.Sum256(body)
	return Envelope{Plan: p, SHA256: hex.EncodeToString(hash[:]), PublicKey: base64.RawStdEncoding.EncodeToString(private.Public().(ed25519.PublicKey)), Signature: base64.RawStdEncoding.EncodeToString(ed25519.Sign(private, append([]byte(signatureDomain), body...)))}, nil
}

func (e Envelope) Validate() error {
	body, err := Canonical(e.Plan)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(body)
	if !digest.MatchString(e.SHA256) || hex.EncodeToString(hash[:]) != e.SHA256 {
		return fmt.Errorf("suite plan checksum mismatch")
	}
	key, err := base64.RawStdEncoding.DecodeString(e.PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid suite signer public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(e.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize || !ed25519.Verify(ed25519.PublicKey(key), append([]byte(signatureDomain), body...), signature) {
		return fmt.Errorf("invalid suite plan signature")
	}
	return nil
}

func (p Plan) Summary() Summary {
	s := Summary{ReleaseID: p.ReleaseID, Name: p.Name, GenreID: p.GenreID, Version: p.ReleaseVersion, GameCount: len(p.Games)}
	for _, g := range p.Games {
		if g.Source.Kind == "import" {
			s.ImportCount++
		}
	}
	return s
}
