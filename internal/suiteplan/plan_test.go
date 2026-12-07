package suiteplan

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/KdotIV/NostalgiaCade/internal/gamemetadata"
)

func testPlan() Plan {
	var dolphin emucatalog.Package
	for _, p := range emucatalog.Builtin().Packages {
		if p.Slug == "dolphin" {
			dolphin = p
		}
	}
	return Plan{Version: 1, ReleaseID: "00000000-0000-0000-0000-000000000001", SuiteID: "00000000-0000-0000-0000-000000000002", Name: "Synthetic suite", GenreID: "racing", ReleaseVersion: 1,
		Games: []Game{{ID: "synthetic-game", EditionID: "00000000-0000-0000-0000-000000000003", Title: "Synthetic game", EmulatorID: "dolphin", EmulatorReleaseID: "00000000-0000-0000-0000-000000000004", Metadata: gamemetadata.Details{EditionID: "00000000-0000-0000-0000-000000000003", Platform: "gamecube", PlayersMin: 1, PlayersMax: 2}, Source: Source{Kind: "https", ArtifactID: "00000000-0000-0000-0000-000000000005", URL: "https://games.example.org/game.iso", Filename: "game.iso", Format: "iso", SHA256: strings.Repeat("a", 64), Bytes: 1024, InstalledBytes: 1024}}}, Emulators: []emucatalog.Package{dolphin}, Prerequisites: []Prerequisite{}}
}

func TestFrozenPlanSignatureAndRotation(t *testing.T) {
	key := strings.Repeat("secret-for-tests", 3)
	e, err := Sign(testPlan(), key)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Validate(); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(e)
	if strings.Contains(string(raw), key) {
		t.Fatal("publication secret entered envelope")
	}
	var restored Envelope
	if json.Unmarshal(raw, &restored) != nil || restored.Validate() != nil {
		t.Fatal("JSON round trip changed signed plan")
	}
	again, err := Sign(testPlan(), key)
	if err != nil || again.SHA256 != e.SHA256 || again.Signature != e.Signature {
		t.Fatal("same plan is not deterministic")
	}
	rotated, err := Sign(testPlan(), strings.Repeat("different-key", 4))
	if err != nil || rotated.PublicKey == e.PublicKey || rotated.SHA256 != e.SHA256 || e.Validate() != nil {
		t.Fatal("key rotation changed content or invalidated old signature")
	}
	restored.Plan.Games[0].Source.SHA256 = strings.Repeat("b", 64)
	if restored.Validate() == nil {
		t.Fatal("changed game contents accepted")
	}
	if _, err = Sign(testPlan(), "short"); err == nil {
		t.Fatal("weak publisher key accepted")
	}
}

func TestPlanRejectsUnusableOrAmbiguousContent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Plan)
	}{
		{"duplicate edition", func(p *Plan) { g := p.Games[0]; g.ID = "other"; p.Games = append(p.Games, g) }},
		{"conflicting emulator releases", func(p *Plan) {
			g := p.Games[0]
			g.ID = "other"
			g.EditionID = "00000000-0000-0000-0000-000000000006"
			g.Metadata.EditionID = g.EditionID
			g.EmulatorReleaseID = "00000000-0000-0000-0000-000000000007"
			p.Games = append(p.Games, g)
		}},
		{"wrong edition metadata", func(p *Plan) { p.Games[0].Metadata.EditionID = "00000000-0000-0000-0000-000000000006" }},
		{"capability URL in frozen plan", func(p *Plan) { p.Games[0].Source.URL += "?ticket=secret" }},
		{"ticket missing file pin", func(p *Plan) { p.Games[0].Source.Kind = "ticket"; p.Games[0].Source.URL = "" }},
		{"filename traversal", func(p *Plan) { p.Games[0].Source.Filename = "../game.iso" }},
		{"format mismatch", func(p *Plan) { p.Games[0].Source.Format = "zip" }},
		{"unsupported image", func(p *Plan) { p.Games[0].Source.Filename = "game.txt"; p.Games[0].Source.Format = "txt" }},
		{"unknown source", func(p *Plan) { p.Games[0].Source.Kind = "local-path" }},
		{"invalid prerequisite", func(p *Plan) {
			p.Prerequisites = []Prerequisite{{Emulator: "dolphin", Kind: "config", RelativePath: "../secret", GuideURL: "https://example.org", Note: "Configuration"}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPlan()
			tc.mutate(&p)
			if p.Validate() == nil {
				t.Fatal("unsafe plan accepted")
			}
		})
	}
	p := testPlan()
	p.Games[0].Source = Source{Kind: "import"}
	if p.Validate() != nil || p.Summary().ImportCount != 1 {
		t.Fatal("explicit unknown local import rejected")
	}
	p = testPlan()
	p.Games[0].Source.Kind = "ticket"
	p.Games[0].Source.URL = ""
	p.Games[0].Source.ProviderFileID = "file_123456789"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
}
