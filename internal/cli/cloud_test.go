package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/KdotIV/NostalgiaCade/internal/gamemetadata"
	"github.com/KdotIV/NostalgiaCade/internal/library"
	"github.com/KdotIV/NostalgiaCade/internal/suiteplan"
	"github.com/gofrs/flock"
)

type fakeSuiteCatalog struct {
	plan     suiteplan.Envelope
	empty    bool
	checkErr error
	tickets  int
	checks   int
	origin   string
}

func (f *fakeSuiteCatalog) URL() string {
	if f.origin != "" {
		return f.origin
	}
	return "https://catalog.example.test"
}
func (f *fakeSuiteCatalog) Check(context.Context) error { f.checks++; return f.checkErr }
func (f *fakeSuiteCatalog) Suites(context.Context) ([]suiteplan.Summary, error) {
	if f.empty {
		return []suiteplan.Summary{}, nil
	}
	p := f.plan.Plan
	imports := 0
	for _, game := range p.Games {
		if game.Source.Kind == "import" {
			imports++
		}
	}
	return []suiteplan.Summary{{ReleaseID: p.ReleaseID, Name: p.Name, GenreID: p.GenreID, Version: p.ReleaseVersion, GameCount: len(p.Games), ImportCount: imports}}, nil
}
func (f *fakeSuiteCatalog) SuitePlan(_ context.Context, id string) (suiteplan.Envelope, error) {
	if id != f.plan.Plan.ReleaseID {
		return suiteplan.Envelope{}, fmt.Errorf("unexpected release")
	}
	return f.plan, nil
}
func (f *fakeSuiteCatalog) GameTicket(_ context.Context, id, sum string, size int64) (string, error) {
	f.tickets++
	for _, game := range f.plan.Plan.Games {
		if game.Source.ArtifactID == id && game.Source.SHA256 == sum && game.Source.Bytes == size {
			return f.URL() + "/v1/downloads/artifacts/" + id + "?ticket=ephemeral-" + fmt.Sprint(f.tickets), nil
		}
	}
	return "", fmt.Errorf("unexpected content identity")
}

type fakeCloudCore struct {
	t                 *testing.T
	dir               string
	setup             library.Setup
	operations        map[string]library.Operation
	requests          map[string]library.Request
	submitted         []library.Request
	games             []library.Game
	revision          int64
	failedSwitches    int
	loseSwitchReply   bool
	missingFirmware   bool
	mutations         int
	activeManifest    library.Manifest
	activeOperationID string
}

func (f *fakeCloudCore) result(target, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}
func (f *fakeCloudCore) call(_ context.Context, method string, params, target any) error {
	switch method {
	case "setup.status":
		return f.result(target, f.setup)
	case "setup.configure":
		setup, err := library.NormalizeSetup(params.(library.Setup), f.dir)
		if err != nil {
			return err
		}
		if f.setup.Configured && setup.Paths != f.setup.Paths {
			return fmt.Errorf("paths changed")
		}
		setup.Configured = true
		f.setup = setup
		f.mutations++
		return f.result(target, setup)
	case "emulators.profile":
		return f.result(target, library.ProfileStatus{Prepared: true, Ready: !f.missingFirmware, Missing: []string{"BIOS"}})
	case "session.status":
		return f.result(target, library.Session{State: "idle"})
	case "operations.byKey":
		op, ok := f.operations[params.(map[string]string)["key"]]
		return f.result(target, struct {
			Found     bool              `json:"found"`
			Operation library.Operation `json:"operation"`
		}{ok, op})
	case "operations.submit":
		r := params.(library.Request)
		body, err := os.ReadFile(filepath.Join(f.dir, "suite-onboarding.json"))
		if err != nil || !bytes.Contains(body, []byte(r.Key)) {
			f.t.Fatal("operation submitted before stable key was persisted", err)
		}
		if bytes.Contains(body, []byte("ephemeral-")) {
			f.t.Fatal("download capability leaked into checkpoint")
		}
		if old, ok := f.requests[r.Key]; ok {
			if !reflect.DeepEqual(old, r) {
				return fmt.Errorf("idempotency_conflict")
			}
			return f.result(target, f.operations[r.Key])
		}
		f.requests[r.Key] = r
		f.submitted = append(f.submitted, r)
		f.mutations++
		op := library.Operation{ID: fmt.Sprintf("%032x", len(f.requests)), Kind: r.Kind, State: "completed", Phase: "done"}
		if r.Kind == "switch" {
			if r.Switch.ExpectedRevision != f.revision {
				return fmt.Errorf("stale_plan")
			}
			if len(r.Switch.Manifest.Emulators) != 1 {
				f.t.Fatal("emulator pin not forwarded to core")
			}
			f.revision++
			if f.failedSwitches > 0 {
				f.failedSwitches--
				op.State = "failed"
				op.Error = "download_rejected: download server returned 401"
			} else {
				f.activeManifest = r.Switch.Manifest
				f.activeOperationID = op.ID
				f.games = nil
				for _, game := range r.Switch.Manifest.Games {
					f.games = append(f.games, library.Game{ID: "suite-" + r.Switch.Manifest.GenreID + "-" + game.ID, Scope: "suite", GenreID: r.Switch.Manifest.GenreID, EmulatorID: game.EmulatorID, Metadata: game.Metadata, Available: true})
				}
			}
		}
		f.operations[r.Key] = op
		if r.Kind == "switch" && f.loseSwitchReply {
			f.loseSwitchReply = false
			return fmt.Errorf("IPC reply interrupted")
		}
		return f.result(target, op)
	case "operations.retry":
		id := params.(map[string]string)["id"]
		for key, op := range f.operations {
			if op.ID == id {
				if op.Kind == "switch" {
					f.t.Fatal("expired ticket switch was replayed unchanged")
				}
				op.State = "completed"
				f.operations[key] = op
				return f.result(target, op)
			}
		}
		return fmt.Errorf("unknown operation")
	case "operations.get":
		id := params.(map[string]string)["id"]
		for _, op := range f.operations {
			if op.ID == id {
				return f.result(target, op)
			}
		}
		return fmt.Errorf("unknown operation")
	case "library.plan":
		return f.result(target, library.Plan{Revision: f.revision, RequiredBytes: 100, AcquireBytes: 100, RemoveGames: []string{"old-managed"}})
	case "library.games":
		return f.result(target, f.games)
	case "library.verify":
		var request struct {
			Manifest    library.Manifest `json:"manifest"`
			OperationID string           `json:"operationId"`
		}
		if err := f.result(&request, params); err != nil {
			return err
		}
		expected := f.activeManifest
		expected.Games = append([]library.Entry(nil), expected.Games...)
		for i := range expected.Games {
			expected.Games[i].Source.URL = ""
		}
		for i := range request.Manifest.Games {
			request.Manifest.Games[i].Source.URL = ""
		}
		if f.missingFirmware || request.OperationID != f.activeOperationID || !reflect.DeepEqual(expected, request.Manifest) {
			return fmt.Errorf("active suite content or profile differs from pinned installation")
		}
		return f.result(target, struct {
			Ready     bool   `json:"ready"`
			ReleaseID string `json:"releaseId"`
			GameCount int    `json:"gameCount"`
		}{true, expected.ID, len(expected.Games)})
	default:
		return fmt.Errorf("unexpected IPC method %s", method)
	}
}

func fixtureEnvelope(t *testing.T, source suiteplan.Source) suiteplan.Envelope {
	t.Helper()
	var pkg emucatalog.Package
	for _, p := range emucatalog.Builtin().Packages {
		if p.Slug == "dolphin" {
			pkg = p
		}
	}
	const edition = "33333333-3333-4333-8333-333333333333"
	plan := suiteplan.Plan{Version: 1, ReleaseID: "11111111-1111-4111-8111-111111111111", SuiteID: "22222222-2222-4222-8222-222222222222", Name: "Synthetic suite", GenreID: "racing", ReleaseVersion: 1,
		Games: []suiteplan.Game{{ID: "sample", EditionID: edition, Title: "Synthetic game", EmulatorID: "dolphin", EmulatorReleaseID: "44444444-4444-4444-8444-444444444444", Metadata: gamemetadata.Details{EditionID: edition, Platform: "gamecube"}, Source: source}}, Emulators: []emucatalog.Package{pkg}, Prerequisites: []suiteplan.Prerequisite{}}
	envelope, err := suiteplan.Sign(plan, strings.Repeat("signing-key", 4))
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}
func fixtureTicketSource() suiteplan.Source {
	return suiteplan.Source{Kind: "ticket", ArtifactID: "55555555-5555-4555-8555-555555555555", ProviderFileID: "synthetic-drive-asset", Filename: "homebrew.dol", Format: "dol", SHA256: strings.Repeat("a", 64), Bytes: 100}
}
func fixtureCloud(t *testing.T, answers []string) (*cloudGuide, *fakeSuiteCatalog, *fakeCloudCore, *bytes.Buffer) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	out := &bytes.Buffer{}
	core := &fakeCloudCore{t: t, dir: dir, operations: map[string]library.Operation{}, requests: map[string]library.Request{}, revision: 1}
	setup, err := library.NormalizeSetup(library.Setup{Root: filepath.Join(filepath.Dir(dir), "content"), DownloadHosts: []string{"already.example.test"}}, dir)
	if err != nil {
		t.Fatal(err)
	}
	setup.Configured = true
	core.setup = setup
	guide := &cloudGuide{dataDir: dir, call: core.call, prompt: scriptedPrompt(t, answers, out), out: out}
	api := &fakeSuiteCatalog{plan: fixtureEnvelope(t, fixtureTicketSource())}
	return guide, api, core, out
}

func TestCloudOnboardingInstallsPinnedSuiteWithoutJSONOrManualHosts(t *testing.T) {
	g, api, core, out := fixtureCloud(t, nil)
	root := filepath.Join(filepath.Dir(core.dir), "chosen")
	core.setup = library.Setup{}
	g.prompt = scriptedPrompt(t, []string{"1", root, "1", "yes", "yes"}, out)
	if err := g.run(context.Background(), api, false); err != nil {
		t.Fatal(err)
	}
	if !core.setup.Configured || core.setup.Paths.ROMs != filepath.Join(root, "ROMs") || !strings.Contains(strings.Join(core.setup.DownloadHosts, ","), "catalog.example.test") {
		t.Fatal("user-selected storage or derived hosts missing")
	}
	if len(core.submitted) != 3 || core.submitted[0].Kind != "emulator_install" || core.submitted[1].Kind != "emulator_prepare" || core.submitted[2].Kind != "switch" {
		t.Fatal("wrong install sequence")
	}
	pin := core.submitted[2].Switch.Manifest.Emulators[0]
	if pin.Version != api.plan.Plan.Emulators[0].Version || pin.SHA256 != api.plan.Plan.Emulators[0].SHA256 {
		t.Fatal("emulator pin drifted")
	}
	body, _ := os.ReadFile(g.checkpointPath())
	if strings.Contains(string(body)+out.String(), "ephemeral-") {
		t.Fatal("temporary ticket printed or checkpointed")
	}
	cp, err := g.loadCheckpoint()
	if err != nil || !cp.Completed {
		t.Fatal("completion not persisted", err)
	}
	if !strings.Contains(out.String(), "Suite onboarding complete") {
		t.Fatal("completion missing")
	}
}

func TestCloudFailedSwitchRefreshesTicketAndRevisionWithoutChangingRelease(t *testing.T) {
	g, api, core, out := fixtureCloud(t, []string{"1", "yes", "yes"})
	core.failedSwitches = 1
	if err := g.run(context.Background(), api, false); err == nil || !strings.Contains(err.Error(), "onboard --resume") {
		t.Fatal("failed switch did not leave actionable retry", err)
	}
	cp, err := g.loadCheckpoint()
	if err != nil || cp.Completed {
		t.Fatal("failed installation incorrectly completed")
	}
	first := core.submitted[2]
	g.prompt = scriptedPrompt(t, []string{"yes", "yes"}, out)
	if err = g.run(context.Background(), api, true); err != nil {
		t.Fatal(err)
	}
	if len(core.submitted) != 4 || api.tickets != 2 {
		t.Fatal("resume repeated emulator work or failed to refresh ticket")
	}
	last := core.submitted[3]
	if last.Key == first.Key || last.Switch.ExpectedRevision == first.Switch.ExpectedRevision || last.Switch.Manifest.ID != first.Switch.Manifest.ID || last.Switch.Manifest.Games[0].Source.URL == first.Switch.Manifest.Games[0].Source.URL {
		t.Fatal("retry did not retain release and refresh only acquisition attempt")
	}
	if !reflect.DeepEqual(last.Switch.Manifest.Emulators, first.Switch.Manifest.Emulators) {
		t.Fatal("emulator pins changed on retry")
	}
}

func TestCloudLostSubmitReplyIsReconciledBySavedKey(t *testing.T) {
	g, api, core, out := fixtureCloud(t, []string{"1", "yes", "yes"})
	core.loseSwitchReply = true
	if err := g.run(context.Background(), api, false); err == nil {
		t.Fatal("expected interrupted reply")
	}
	cp, err := g.loadCheckpoint()
	if err != nil || cp.Steps[len(cp.Steps)-1].OperationID != "" {
		t.Fatal("crash gap not reproduced", err)
	}
	g.prompt = scriptedPrompt(t, []string{"yes"}, out)
	if err = g.run(context.Background(), api, true); err != nil {
		t.Fatal(err)
	}
	if len(core.submitted) != 3 || api.tickets != 1 {
		t.Fatal("resume duplicated destructive work or minted unnecessary capability")
	}
	cp, err = g.loadCheckpoint()
	if err != nil || cp.Steps[len(cp.Steps)-1].OperationID == "" || !cp.Completed {
		t.Fatal("operation identity not reconciled", err)
	}
}

func TestCloudResumeRejectsOriginDigestKeyAndImportChanges(t *testing.T) {
	for _, change := range []string{"origin", "digest", "key", "import"} {
		t.Run(change, func(t *testing.T) {
			g, api, core, out := fixtureCloud(t, nil)
			if change == "import" {
				api.plan = fixtureEnvelope(t, suiteplan.Source{Kind: "import"})
				path := filepath.Join(filepath.Dir(core.dir), "local.dol")
				if err := os.WriteFile(path, []byte("homebrew"), 0600); err != nil {
					t.Fatal(err)
				}
				g.prompt = scriptedPrompt(t, []string{"1", path, "yes", "no"}, out)
			} else {
				g.prompt = scriptedPrompt(t, []string{"1", "yes", "no"}, out)
			}
			if err := g.run(context.Background(), api, false); err == nil {
				t.Fatal("expected cancellation before switch")
			}
			cp, err := g.loadCheckpoint()
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "origin":
				api.origin = "https://other.example.test"
			case "digest":
				api.plan.Plan.ReleaseVersion++
				api.plan, err = suiteplan.Sign(api.plan.Plan, strings.Repeat("signing-key", 4))
			case "key":
				api.plan, err = suiteplan.Sign(api.plan.Plan, strings.Repeat("rotated-key", 4))
			case "import":
				err = os.WriteFile(cp.Imports[0].Path, []byte("modified"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			before := core.mutations
			g.prompt = scriptedPrompt(t, nil, out)
			if err = g.run(context.Background(), api, true); err == nil {
				t.Fatal("changed identity was accepted")
			}
			if core.mutations != before {
				t.Fatal("changed identity mutated the cabinet")
			}
		})
	}
}

func TestCloudCancelEmptyCatalogAndPrerequisitesDoNotReplaceGames(t *testing.T) {
	for _, condition := range []string{"empty", "cancel", "missing-firmware", "denied"} {
		t.Run(condition, func(t *testing.T) {
			g, api, core, _ := fixtureCloud(t, []string{"1", "no"})
			switch condition {
			case "empty":
				api.empty = true
			case "denied":
				api.checkErr = fmt.Errorf("operator access rejected")
			case "missing-firmware":
				core.missingFirmware = true
				g.prompt = scriptedPrompt(t, []string{"1", "yes"}, g.out.(*bytes.Buffer))
			}
			if err := g.run(context.Background(), api, false); err == nil {
				t.Fatal("expected safe stop")
			}
			for _, r := range core.submitted {
				if r.Kind == "switch" {
					t.Fatal("game mutation occurred before prerequisites/confirmation")
				}
			}
			if condition != "missing-firmware" && core.mutations != 0 {
				t.Fatal("cancellation/empty/denied catalog mutated storage")
			}
		})
	}
}

func TestCloudCoordinatorLockAndMalformedCheckpoint(t *testing.T) {
	g, api, _, _ := fixtureCloud(t, nil)
	if err := os.MkdirAll(g.dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	lock := flock.New(filepath.Join(g.dataDir, "suite-onboarding.lock"))
	locked, err := lock.TryLock()
	if err != nil || !locked {
		t.Fatal(err)
	}
	if err = g.run(context.Background(), api, false); err == nil || api.checks != 0 {
		t.Fatal("second coordinator was allowed", err)
	}
	if err = lock.Unlock(); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(g.checkpointPath(), []byte(`{"version":1,"unexpected":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = g.loadCheckpoint(); err == nil {
		t.Fatal("malformed checkpoint accepted")
	}
}

func TestCloudPendingResumeOfferKeepsSavedPathsAndApprovedHosts(t *testing.T) {
	g, api, core, out := fixtureCloud(t, []string{"1", "yes", "no"})
	paths := core.setup.Paths
	if err := g.run(context.Background(), api, false); err == nil {
		t.Fatal("expected saved canceled install")
	}
	core.setup.DownloadHosts = append(core.setup.DownloadHosts, "operator-added.example.test")
	g.prompt = scriptedPrompt(t, []string{"r", "yes", "yes"}, out)
	if err := g.run(context.Background(), api, false); err != nil {
		t.Fatal(err)
	}
	if paths != core.setup.Paths || !strings.Contains(strings.Join(core.setup.DownloadHosts, ","), "operator-added.example.test") {
		t.Fatal("resume changed paths or removed existing host approval")
	}
}

func TestCloudCompletedResumeVerifiesActualReleaseAndStrictProfile(t *testing.T) {
	for _, drift := range []string{"release", "operation", "content", "profile"} {
		t.Run(drift, func(t *testing.T) {
			g, api, core, out := fixtureCloud(t, []string{"1", "yes", "yes"})
			if err := g.run(context.Background(), api, false); err != nil {
				t.Fatal(err)
			}
			switch drift {
			case "release":
				core.activeManifest.ID = "66666666-6666-4666-8666-666666666666"
			case "operation":
				core.activeOperationID = "other-operation"
			case "content":
				core.activeManifest.Games[0].SHA256 = strings.Repeat("b", 64)
			case "profile":
				core.missingFirmware = true
			}
			g.prompt = scriptedPrompt(t, nil, out)
			before := core.mutations
			if err := g.run(context.Background(), api, true); err == nil {
				t.Fatal("completed checkpoint incorrectly claimed readiness after drift")
			}
			if core.mutations != before {
				t.Fatal("readiness verification mutated the cabinet")
			}
		})
	}
}

func TestCloudMintsTicketOnlyAfterDestructiveConfirmation(t *testing.T) {
	g, api, _, out := fixtureCloud(t, nil)
	answers := scriptedPrompt(t, []string{"1", "yes", "no"}, out)
	g.prompt = func(label string) (string, error) {
		if strings.HasPrefix(label, "Remove the old") && api.tickets != 0 {
			t.Fatal("capability minted before confirmation")
		}
		return answers(label)
	}
	if err := g.run(context.Background(), api, false); err == nil {
		t.Fatal("expected cancellation")
	}
	if api.tickets != 0 {
		t.Fatal("canceled installation minted tickets")
	}
}

func TestCloudCompletedSwitchCanRecoverWithoutOriginalImportMedia(t *testing.T) {
	g, api, core, out := fixtureCloud(t, nil)
	api.plan = fixtureEnvelope(t, suiteplan.Source{Kind: "import"})
	path := filepath.Join(filepath.Dir(core.dir), "homebrew.dol")
	if err := os.WriteFile(path, []byte("synthetic import"), 0600); err != nil {
		t.Fatal(err)
	}
	g.prompt = scriptedPrompt(t, []string{"1", path, "yes", "yes"}, out)
	core.loseSwitchReply = true
	if err := g.run(context.Background(), api, false); err == nil {
		t.Fatal("expected disconnected reply after completed switch")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	g.prompt = scriptedPrompt(t, nil, out)
	if err := g.run(context.Background(), api, true); err != nil {
		t.Fatal("completed retained copy incorrectly required original import media", err)
	}
	if len(core.submitted) != 3 {
		t.Fatal("completed installation was submitted twice")
	}
}
