package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/KdotIV/NostalgiaCade/internal/library"
	"github.com/KdotIV/NostalgiaCade/internal/suiteplan"
	"github.com/gofrs/flock"
	"github.com/google/uuid"
)

type suiteCatalog interface {
	URL() string
	Check(context.Context) error
	Suites(context.Context) ([]suiteplan.Summary, error)
	SuitePlan(context.Context, string) (suiteplan.Envelope, error)
	GameTicket(context.Context, string, string, int64) (string, error)
}

type cloudGuide struct {
	dataDir       string
	call          func(context.Context, string, any, any) error
	prompt        func(string) (string, error)
	out           io.Writer
	nativeOnboard func(string) error
	poll          func(context.Context) error // Test seam; production waits between IPC reads.
}

// This file is operator-side coordination, not a second installation engine.
// The core remains the only owner of file mutation and durable operations.
// Checkpoints contain signed catalog metadata and local choices, never API keys
// or temporary download tickets. A stable key is saved BEFORE submitting work.
type cloudCheckpoint struct {
	Version   int                `json:"version"`
	ID        string             `json:"id"`
	Origin    string             `json:"origin"`
	Envelope  suiteplan.Envelope `json:"envelope"`
	Setup     library.Setup      `json:"setup"`
	Imports   []cloudImport      `json:"imports"`
	Steps     []cloudStep        `json:"steps"`
	Completed bool               `json:"completed"`
}
type cloudImport struct {
	GameID   string `json:"gameId"`
	Path     string `json:"path"`
	Filename string `json:"filename"`
	SHA256   string `json:"sha256"`
	Bytes    int64  `json:"bytes"`
}
type cloudStep struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Key         string `json:"key"`
	OperationID string `json:"operationId,omitempty"`
}

func (g *cloudGuide) checkpointPath() string {
	return filepath.Join(g.dataDir, "suite-onboarding.json")
}

func (g *cloudGuide) run(ctx context.Context, api suiteCatalog, resume bool) error {
	if err := os.MkdirAll(g.dataDir, 0700); err != nil {
		return err
	}
	lockPath := filepath.Join(g.dataDir, "suite-onboarding.lock")
	if info, err := os.Lstat(lockPath); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("onboarding lock is not a regular file")
	}
	lock := flock.New(lockPath)
	locked, err := lock.TryLock()
	if err != nil || !locked {
		return fmt.Errorf("another onboarding guide is already open for this cabinet; close it before continuing")
	}
	defer lock.Unlock()
	fmt.Fprintln(g.out, "NCADE / BACKEND SUITE ONBOARDING\n1 / Verify operator API access")
	if err = api.Check(ctx); err != nil {
		return fmt.Errorf("%w; use api configure to replace a rejected operator key", err)
	}
	cp, err := g.loadCheckpoint()
	if err != nil {
		return err
	}
	var previous *cloudCheckpoint
	if cp != nil && !cp.Completed && !resume {
		answer, err := g.prompt("An unfinished installation is saved. Resume it, choose a new suite, or cancel? [r/n/q]")
		if err != nil {
			return err
		}
		switch strings.ToLower(answer) {
		case "", "r", "resume":
			resume = true
		case "n", "new":
			if err = g.reconcile(ctx, cp, false); err != nil {
				return err
			}
			previous, cp = cp, nil
		default:
			return fmt.Errorf("onboarding canceled; the saved installation is retained")
		}
	}
	if resume {
		if cp == nil {
			return fmt.Errorf("no saved backend installation exists; run onboard to choose a suite")
		}
		if cp.Origin != api.URL() {
			return fmt.Errorf("the saved installation belongs to a different API origin; restore that connection with api configure or choose a new suite")
		}
		current, err := api.SuitePlan(ctx, cp.Envelope.Plan.ReleaseID)
		if err != nil {
			return err
		}
		if err = current.Validate(); err != nil {
			return fmt.Errorf("the backend suite plan is invalid")
		}
		if current.SHA256 != cp.Envelope.SHA256 || current.PublicKey != cp.Envelope.PublicKey || current.Plan.ReleaseID != cp.Envelope.Plan.ReleaseID {
			return fmt.Errorf("the saved release identity, signing key or plan changed; select a new suite explicitly instead of resuming")
		}
		if err = g.reconcile(ctx, cp, true); err != nil {
			return err
		}
		finished := cp.Completed
		if !finished {
			for i := len(cp.Steps) - 1; i >= 0; i-- {
				if cp.Steps[i].Kind != "switch" {
					continue
				}
				op, found, err := g.lookup(ctx, cp, cp.Steps[i].Name)
				if err != nil {
					return err
				}
				finished = found && op.State == "completed"
				break
			}
		}
		if finished {
			if err = g.verifyReady(ctx, api, cp); err != nil {
				return err
			}
			cp.Completed = true
			if err = g.saveCheckpoint(cp); err != nil {
				return err
			}
			fmt.Fprintln(g.out, "Suite onboarding complete. Type exit to return to NCade.")
			return nil
		}
		if err = g.verifyImports(ctx, cp); err != nil {
			return err
		}
	} else {
		cp, err = g.choose(ctx, api)
		if err != nil {
			return err
		}
	}
	g.describe(cp)
	answer, err := g.prompt("Prepare these folders and pinned emulators? Type yes")
	if err != nil {
		return err
	}
	if !strings.EqualFold(answer, "yes") {
		return fmt.Errorf("onboarding canceled before emulator installation; game files are unchanged")
	}
	if previous != nil {
		if err = g.archiveCheckpoint(previous); err != nil {
			return err
		}
	}
	if err = g.saveCheckpoint(cp); err != nil {
		return err
	}
	if err = g.configureStorage(ctx, cp); err != nil {
		return err
	}
	if err = g.prepareEmulators(ctx, cp); err != nil {
		return fmt.Errorf("%w; finish the indicated prerequisites, then run onboard --resume", err)
	}
	if err = g.installGames(ctx, api, cp); err != nil {
		return err
	}
	if err = g.verifyReady(ctx, api, cp); err != nil {
		return err
	}
	cp.Completed = true
	if err = g.saveCheckpoint(cp); err != nil {
		return err
	}
	fmt.Fprintln(g.out, "\nSuite onboarding complete. Return to NCade to choose a game; type exit to close this terminal.")
	return nil
}

func (g *cloudGuide) choose(ctx context.Context, api suiteCatalog) (*cloudCheckpoint, error) {
	var setup library.Setup
	if err := g.call(ctx, "setup.status", nil, &setup); err != nil {
		return nil, err
	}
	if !setup.Configured {
		fmt.Fprintln(g.out, "\n2 / Storage")
		var err error
		setup, err = storagePathsGuide(g.dataDir, g.prompt, g.out)
		if err != nil {
			return nil, err
		}
	}
	suites, err := api.Suites(ctx)
	if err != nil {
		return nil, err
	}
	if len(suites) == 0 {
		return nil, fmt.Errorf("no published installable suites are available; ask your administrator to publish a suite, then retry onboard")
	}
	fmt.Fprintln(g.out, "\n3 / Choose a published suite")
	for i, suite := range suites {
		fmt.Fprintf(g.out, "%d) %s / %s / release %d / %d games / %d local imports\n", i+1, suite.Name, suite.GenreID, suite.Version, suite.GameCount, suite.ImportCount)
	}
	var selected suiteplan.Summary
	for {
		answer, err := g.prompt("Suite number (q to cancel)")
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(answer, "q") {
			return nil, fmt.Errorf("onboarding canceled; game files are unchanged")
		}
		n, err := strconv.Atoi(answer)
		if err != nil || n < 1 || n > len(suites) {
			fmt.Fprintln(g.out, "Choose one of the listed suite numbers.")
			continue
		}
		selected = suites[n-1]
		break
	}
	envelope, err := api.SuitePlan(ctx, selected.ReleaseID)
	if err != nil {
		return nil, err
	}
	if err = envelope.Validate(); err != nil || envelope.Plan.ReleaseID != selected.ReleaseID {
		return nil, fmt.Errorf("backend returned an invalid suite plan")
	}
	hosts, err := cloudDownloadHosts(api.URL(), envelope.Plan)
	if err != nil {
		return nil, err
	}
	setup.DownloadHosts = unionHosts(setup.DownloadHosts, hosts)
	setup, err = library.NormalizeSetup(setup, g.dataDir)
	if err != nil {
		return nil, err
	}
	cp := &cloudCheckpoint{Version: 1, ID: uuid.NewString(), Origin: api.URL(), Envelope: envelope, Setup: setup, Imports: []cloudImport{}, Steps: []cloudStep{}}
	for _, game := range envelope.Plan.Games {
		if game.Source.Kind != "import" {
			continue
		}
		fmt.Fprintf(g.out, "\nLocal import required: %s (%s)\n", game.Title, game.EmulatorID)
		fmt.Fprintf(g.out, "Edition: %s / platform: %s / region: %s\n", game.EditionID, game.Metadata.Platform, game.Metadata.Region)
		if game.Source.SHA256 == "" {
			fmt.Fprintln(g.out, "The catalog has no checksum for this import. Select the stated edition; NCade records your chosen file's fingerprint for later verification.")
		}
		if game.Source.Reference {
			fmt.Fprintln(g.out, "Select EBOOT.BIN inside the complete PS3 game folder. NCade keeps an external reference and never removes the original folder.")
		}
		for {
			path, err := g.prompt("Game image path (q to cancel)")
			if err != nil {
				return nil, err
			}
			if strings.EqualFold(path, "q") {
				return nil, fmt.Errorf("onboarding canceled before installation")
			}
			binding, err := readCloudImport(ctx, game, path)
			if err != nil {
				fmt.Fprintf(g.out, "Cannot use this import: %s\n", err)
				continue
			}
			cp.Imports = append(cp.Imports, binding)
			break
		}
	}
	return cp, nil
}

func (g *cloudGuide) describe(cp *cloudCheckpoint) {
	p := cp.Envelope.Plan
	fmt.Fprintf(g.out, "\nSuite: %s / %s / release %d (%s)\nGames: %d; local imports: %d\n", p.Name, p.GenreID, p.ReleaseVersion, p.ReleaseID, len(p.Games), len(cp.Imports))
	fmt.Fprintf(g.out, "Approved download hosts: %s\n", strings.Join(cp.Setup.DownloadHosts, ", "))
	for _, folder := range []struct{ name, path string }{{"Emulators", cp.Setup.Paths.Emulators}, {"ROMs", cp.Setup.Paths.ROMs}, {"Firmware", cp.Setup.Paths.Firmware}, {"Saves", cp.Setup.Paths.Saves}, {"Settings", cp.Setup.Paths.Settings}, {"Cache", cp.Setup.Paths.Cache}} {
		fmt.Fprintf(g.out, "%s: %s\n", folder.name, folder.path)
	}
	var downloadBytes int64
	unknown := 0
	for _, game := range p.Games {
		if game.Source.Kind != "import" {
			downloadBytes += game.Source.Bytes
		}
		if cloudArchive(game.Source.Filename) && game.Source.InstalledBytes == 0 {
			unknown++
		}
	}
	fmt.Fprintf(g.out, "Game download bytes: %d; archives awaiting size measurement: %d. Disk space is checked again before replacing games.\n", downloadBytes, unknown)
	for _, pkg := range p.Emulators {
		fmt.Fprintf(g.out, "Emulator: %s %s (%d download bytes)\n%s\n", pkg.Name, pkg.Version, pkg.Bytes, pkg.DeploymentReview)
		if requirements, err := json.Marshal(pkg.Requirements); err == nil {
			fmt.Fprintf(g.out, "Published requirements: %s\n", requirements)
		}
	}
	for _, step := range p.Prerequisites {
		fmt.Fprintf(g.out, "Prerequisite / %s / %s: %s\nGuide: %s\n", step.Emulator, step.Kind, step.Note, step.GuideURL)
	}
	fmt.Fprintln(g.out, "Existing saves, settings, firmware, emulators and original imports are retained. Native firmware or controller setup may need operator completion.")
}

func cloudDownloadHosts(origin string, plan suiteplan.Plan) ([]string, error) {
	hosts := []string{}
	for _, pkg := range plan.Emulators {
		hosts = append(hosts, pkg.AllowedHosts...)
	}
	for _, game := range plan.Games {
		raw := game.Source.URL
		if game.Source.Kind == "ticket" {
			raw = origin
		}
		if game.Source.Kind == "import" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Port() != "" || u.User != nil {
			return nil, fmt.Errorf("game installation requires an HTTPS download origin on the standard TLS port")
		}
		hosts = append(hosts, strings.ToLower(u.Hostname()))
	}
	return unionHosts(nil, hosts), nil
}
func unionHosts(a, b []string) []string {
	seen := map[string]bool{}
	for _, h := range append(append([]string{}, a...), b...) {
		seen[strings.ToLower(h)] = true
	}
	result := make([]string, 0, len(seen))
	for h := range seen {
		result = append(result, h)
	}
	sort.Strings(result)
	return result
}
func (g *cloudGuide) configureStorage(ctx context.Context, cp *cloudCheckpoint) error {
	var current library.Setup
	if err := g.call(ctx, "setup.status", nil, &current); err != nil {
		return err
	}
	if current.Configured && current.Paths != cp.Setup.Paths {
		return fmt.Errorf("cabinet storage paths changed since this plan; choose a new installation without relocating existing content")
	}
	cp.Setup.DownloadHosts = unionHosts(current.DownloadHosts, cp.Setup.DownloadHosts)
	var applied library.Setup
	if err := g.call(ctx, "setup.configure", cp.Setup, &applied); err != nil {
		return err
	}
	cp.Setup = applied
	return g.saveCheckpoint(cp)
}

func (g *cloudGuide) prepareEmulators(ctx context.Context, cp *cloudCheckpoint) error {
	for _, pkg := range cp.Envelope.Plan.Emulators {
		if err := g.runStep(ctx, cp, "emulator/"+pkg.Slug+"/install", library.Request{Kind: "emulator_install", Install: &library.EmulatorInstall{Package: pkg}}); err != nil {
			return err
		}
		if err := g.runStep(ctx, cp, "emulator/"+pkg.Slug+"/prepare", library.Request{Kind: "emulator_prepare", Prepare: &library.ProfileRequest{ID: pkg.Slug}}); err != nil {
			return err
		}
		var state library.ProfileStatus
		if err := g.call(ctx, "emulators.profile", library.ProfileRequest{ID: pkg.Slug}, &state); err != nil {
			return err
		}
		if !state.Ready {
			if g.nativeOnboard == nil {
				return fmt.Errorf("%s requires firmware/configuration; run emulator onboard --id %s", pkg.Slug, pkg.Slug)
			}
			if err := g.nativeOnboard(pkg.Slug); err != nil {
				return err
			}
			var session library.Session
			if err := g.call(ctx, "session.status", nil, &session); err != nil {
				return err
			}
			if session.State == "running" {
				if _, err := g.prompt("Complete native configuration, close the emulator, then press Enter"); err != nil {
					return err
				}
				if err := g.call(ctx, "session.status", nil, &session); err != nil {
					return err
				}
				if session.State == "running" {
					return fmt.Errorf("%s is still open; finish and close it before resuming", pkg.Slug)
				}
			}
			if err := g.call(ctx, "emulators.profile", library.ProfileRequest{ID: pkg.Slug}, &state); err != nil {
				return err
			}
			if !state.Ready {
				return fmt.Errorf("%s still needs %s", pkg.Slug, strings.Join(state.Missing, ", "))
			}
		}
	}
	return nil
}

func (g *cloudGuide) installGames(ctx context.Context, api suiteCatalog, cp *cloudCheckpoint) error {
	attempt := 1
	for _, step := range cp.Steps {
		if step.Kind != "switch" {
			continue
		}
		op, found, err := g.lookup(ctx, cp, step.Name)
		if err != nil {
			return err
		}
		if found {
			if op.State == "pending" || op.State == "running" {
				op, err = g.wait(ctx, op)
				if err != nil {
					return err
				}
			}
			if op.State == "completed" {
				return nil
			}
			attempt++
		}
	}
	name := fmt.Sprintf("suite/switch/%d", attempt)
	step, err := g.step(cp, name, "switch")
	if err != nil {
		return err
	}
	manifest, err := g.manifest(ctx, api, cp, false)
	if err != nil {
		return fmt.Errorf("%w; the pinned installation is saved, run onboard --resume to retry", err)
	}
	var plan library.Plan
	if err = g.call(ctx, "library.plan", manifest, &plan); err != nil {
		return err
	}
	fmt.Fprintf(g.out, "\n4 / Local installation review\nRemove %d old managed entries first; reclaim %d bytes; acquire %d bytes; required free bytes %d.\n", len(plan.RemoveGames), plan.ReclaimBytes, plan.AcquireBytes, plan.RequiredBytes)
	if plan.UnmeasuredArchives != 0 {
		fmt.Fprintf(g.out, "%d archives still need extracted-size measurement; the disk estimate is a lower bound.\n", plan.UnmeasuredArchives)
	}
	fmt.Fprintln(g.out, "Only old NCade-managed suite games are removed. The old suite is not restored automatically if acquisition fails; saves, settings and originals remain.")
	answer, err := g.prompt("Remove the old managed games and install this suite? Type yes")
	if err != nil {
		return err
	}
	if !strings.EqualFold(answer, "yes") {
		return fmt.Errorf("suite installation canceled; use onboard --resume to continue the saved plan")
	}
	// The review may stay open for hours. Mint capabilities only after the
	// operator confirms; immutable release/content pins remain unchanged.
	manifest, err = g.manifest(ctx, api, cp, true)
	if err != nil {
		return fmt.Errorf("%w; no game operation was submitted, run onboard --resume to retry", err)
	}
	request := library.Request{Key: step.Key, Kind: "switch", Switch: &library.SwitchRequest{Manifest: manifest, ExpectedRevision: plan.Revision}}
	var operation library.Operation
	if err = g.call(ctx, "operations.submit", request, &operation); err != nil {
		return fmt.Errorf("suite submission could not be confirmed; run onboard --resume to reconcile the saved operation: %w", err)
	}
	if err = g.remember(cp, name, operation); err != nil {
		return err
	}
	_, err = g.wait(ctx, operation)
	return err
}

func (g *cloudGuide) manifest(ctx context.Context, api suiteCatalog, cp *cloudCheckpoint, tickets bool) (library.Manifest, error) {
	p := cp.Envelope.Plan
	manifest := library.Manifest{Version: 1, ID: p.ReleaseID, GenreID: p.GenreID, Games: []library.Entry{}}
	for _, pkg := range p.Emulators {
		manifest.Emulators = append(manifest.Emulators, library.EmulatorRequirement{ID: pkg.Slug, Version: pkg.Version, SHA256: pkg.SHA256})
	}
	for _, game := range p.Games {
		s := game.Source
		entry := library.Entry{ID: game.ID, Title: game.Title, EmulatorID: game.EmulatorID, Metadata: game.Metadata, Filename: s.Filename, SHA256: s.SHA256, Bytes: s.Bytes, InstalledBytes: s.InstalledBytes, Reference: s.Reference}
		switch s.Kind {
		case "ticket":
			link := api.URL() + "/v1/downloads/artifacts/" + s.ArtifactID
			if tickets {
				var err error
				link, err = api.GameTicket(ctx, s.ArtifactID, s.SHA256, s.Bytes)
				if err != nil {
					return manifest, err
				}
			}
			entry.Source = library.Source{Kind: "download", URL: link, Authorized: true}
		case "https":
			entry.Source = library.Source{Kind: "download", URL: s.URL, Authorized: true}
		case "import":
			found := false
			for _, binding := range cp.Imports {
				if binding.GameID != game.ID {
					continue
				}
				entry.Filename, entry.SHA256, entry.Bytes = binding.Filename, binding.SHA256, binding.Bytes
				entry.Source = library.Source{Kind: "local", Path: binding.Path}
				found = true
			}
			if !found {
				return manifest, fmt.Errorf("local import selection is missing; choose a new suite installation")
			}
		default:
			return manifest, fmt.Errorf("unsupported suite source")
		}
		manifest.Games = append(manifest.Games, entry)
	}
	return manifest, nil
}

func (g *cloudGuide) runStep(ctx context.Context, cp *cloudCheckpoint, name string, request library.Request) error {
	step, err := g.step(cp, name, request.Kind)
	if err != nil {
		return err
	}
	op, found, err := g.lookup(ctx, cp, name)
	if err != nil {
		return err
	}
	if found {
		if op.State == "failed" || op.State == "canceled" {
			if err = g.call(ctx, "operations.retry", map[string]string{"id": op.ID}, &op); err != nil {
				return err
			}
		}
	} else {
		request.Key = step.Key
		if err = g.call(ctx, "operations.submit", request, &op); err != nil {
			return fmt.Errorf("operation submission could not be confirmed; run onboard --resume: %w", err)
		}
	}
	if err = g.remember(cp, name, op); err != nil {
		return err
	}
	_, err = g.wait(ctx, op)
	return err
}
func (g *cloudGuide) step(cp *cloudCheckpoint, name, kind string) (cloudStep, error) {
	for _, step := range cp.Steps {
		if step.Name == name {
			if step.Kind != kind {
				return step, fmt.Errorf("saved operation kind is inconsistent")
			}
			return step, nil
		}
	}
	step := cloudStep{Name: name, Kind: kind, Key: "onboard-" + cp.ID + "-" + strconv.Itoa(len(cp.Steps))}
	cp.Steps = append(cp.Steps, step)
	return step, g.saveCheckpoint(cp)
}
func (g *cloudGuide) remember(cp *cloudCheckpoint, name string, op library.Operation) error {
	for i := range cp.Steps {
		step := &cp.Steps[i]
		if step.Name != name {
			continue
		}
		if op.ID == "" || op.Kind != step.Kind || step.OperationID != "" && step.OperationID != op.ID {
			return fmt.Errorf("core operation differs from the saved installation")
		}
		step.OperationID = op.ID
		return g.saveCheckpoint(cp)
	}
	return fmt.Errorf("saved operation step is missing")
}
func (g *cloudGuide) lookup(ctx context.Context, cp *cloudCheckpoint, name string) (library.Operation, bool, error) {
	for _, step := range cp.Steps {
		if step.Name != name {
			continue
		}
		var result struct {
			Found     bool              `json:"found"`
			Operation library.Operation `json:"operation"`
		}
		if err := g.call(ctx, "operations.byKey", map[string]string{"key": step.Key}, &result); err != nil {
			return result.Operation, false, err
		}
		if !result.Found && step.OperationID != "" {
			return result.Operation, false, fmt.Errorf("saved local operation no longer exists; choose a new suite installation")
		}
		if result.Found {
			if err := g.remember(cp, name, result.Operation); err != nil {
				return result.Operation, true, err
			}
		}
		return result.Operation, result.Found, nil
	}
	return library.Operation{}, false, fmt.Errorf("saved operation step is missing")
}
func (g *cloudGuide) reconcile(ctx context.Context, cp *cloudCheckpoint, wait bool) error {
	for _, step := range cp.Steps {
		op, found, err := g.lookup(ctx, cp, step.Name)
		if err != nil {
			return err
		}
		if !found || op.State != "pending" && op.State != "running" {
			continue
		}
		if !wait {
			return fmt.Errorf("operation %s is still running; resume it or use operation cancel --id %s before choosing another suite", op.ID, op.ID)
		}
		if op, err = g.wait(ctx, op); err != nil {
			if ctx.Err() != nil || op.State != "failed" && op.State != "canceled" {
				return err
			}
			// The interrupted attempt is now terminal. The normal flow offers
			// reviewed retry; it never cancels or silently replaces active work.
		}
	}
	return nil
}
func (g *cloudGuide) wait(ctx context.Context, op library.Operation) (library.Operation, error) {
	previous := ""
	for {
		state := op.State + " / " + op.Phase
		if state != previous {
			fmt.Fprintf(g.out, "%s  %s\n", op.ID, state)
			previous = state
		}
		switch op.State {
		case "completed":
			return op, nil
		case "failed", "canceled":
			return op, fmt.Errorf("%s: %s (operation %s); run onboard --resume to retry the pinned installation", op.State, op.Error, op.ID)
		case "pending", "running":
		default:
			return op, fmt.Errorf("core returned an unknown operation state")
		}
		var err error
		if g.poll != nil {
			err = g.poll(ctx)
		} else {
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
		if err != nil {
			return op, fmt.Errorf("operator disconnected; operation %s may continue in the core. Run onboard --resume to reconnect", op.ID)
		}
		if err = g.call(ctx, "operations.get", map[string]string{"id": op.ID}, &op); err != nil {
			return op, fmt.Errorf("lost contact with operation %s; run onboard --resume to reconcile", op.ID)
		}
	}
}

func (g *cloudGuide) verifyReady(ctx context.Context, api suiteCatalog, cp *cloudCheckpoint) error {
	manifest, err := g.manifest(ctx, api, cp, false)
	if err != nil {
		return err
	}
	operationID := ""
	for _, step := range cp.Steps {
		if step.Kind == "switch" {
			operationID = step.OperationID
		}
	}
	if operationID == "" {
		return fmt.Errorf("the saved installation has no confirmed game operation; resume onboarding")
	}
	var verified library.Verification
	request := library.VerifyRequest{Manifest: manifest, OperationID: operationID}
	if err = g.call(ctx, "library.verify", request, &verified); err != nil {
		return fmt.Errorf("installed suite verification failed: %w", err)
	}
	if !verified.Ready || verified.ReleaseID != cp.Envelope.Plan.ReleaseID || verified.GameCount != len(cp.Envelope.Plan.Games) {
		return fmt.Errorf("the installed suite no longer matches the saved release; inspect its emulator profiles and game content")
	}
	var games []library.Game
	if err := g.call(ctx, "library.games", nil, &games); err != nil {
		return err
	}
	actual := map[string]library.Game{}
	for _, game := range games {
		if game.Scope == "suite" {
			actual[game.ID] = game
		}
	}
	if len(actual) != len(cp.Envelope.Plan.Games) {
		return fmt.Errorf("installed suite is incomplete; inspect games and resume onboarding")
	}
	for _, expected := range cp.Envelope.Plan.Games {
		game, ok := actual["suite-"+cp.Envelope.Plan.GenreID+"-"+expected.ID]
		if !ok || !game.Available || game.EmulatorID != expected.EmulatorID || game.Metadata.EditionID != expected.EditionID {
			return fmt.Errorf("suite is installed but a game or prerequisite is not ready; inspect emulator status before player use")
		}
	}
	fmt.Fprintf(g.out, "%s: %d installed games are ready in NCade.\n", cp.Envelope.Plan.Name, len(actual))
	return nil
}

func cloudArchive(name string) bool {
	lower := strings.ToLower(name)
	for _, suffix := range []string{".zip", ".7z", ".rar", ".tar.gz", ".tgz", ".tagz"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}
func readCloudImport(ctx context.Context, game suiteplan.Game, source string) (cloudImport, error) {
	var binding cloudImport
	if source == "" {
		return binding, fmt.Errorf("select a game file")
	}
	path, err := filepath.Abs(source)
	if err != nil {
		return binding, fmt.Errorf("invalid source path")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 128*1024*1024*1024 {
		return binding, fmt.Errorf("select a regular nonempty supported game file of at most 128 GiB")
	}
	name := filepath.Base(path)
	if game.Source.Filename != "" {
		name = game.Source.Filename
	}
	if game.Source.Reference {
		if game.EmulatorID != "rpcs3" || !strings.EqualFold(filepath.Base(path), "EBOOT.BIN") {
			return binding, fmt.Errorf("select EBOOT.BIN within the complete referenced PS3 game folder")
		}
	} else if !cloudArchive(name) && !emucatalog.SupportsGameImage(game.EmulatorID, name) {
		return binding, fmt.Errorf("this emulator needs a supported self-contained game image")
	}
	file, err := os.Open(path)
	if err != nil {
		return binding, fmt.Errorf("could not read the selected game file")
	}
	defer file.Close()
	hash := sha256.New()
	buffer := make([]byte, 256*1024)
	var count int64
	for {
		if err = ctx.Err(); err != nil {
			return binding, err
		}
		n, readErr := file.Read(buffer)
		if n > 0 {
			hash.Write(buffer[:n])
			count += int64(n)
			if count > info.Size() {
				return binding, fmt.Errorf("source changed while being inspected")
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return binding, fmt.Errorf("could not finish reading the selected game file")
		}
	}
	sum := fmt.Sprintf("%x", hash.Sum(nil))
	if count != info.Size() || game.Source.Bytes != 0 && game.Source.Bytes != count || game.Source.SHA256 != "" && game.Source.SHA256 != sum {
		return binding, fmt.Errorf("selected file does not match the pinned edition size/checksum")
	}
	return cloudImport{GameID: game.ID, Path: path, Filename: name, SHA256: sum, Bytes: count}, nil
}
func (g *cloudGuide) verifyImports(ctx context.Context, cp *cloudCheckpoint) error {
	for _, game := range cp.Envelope.Plan.Games {
		if game.Source.Kind != "import" {
			continue
		}
		found := false
		for _, binding := range cp.Imports {
			if binding.GameID != game.ID {
				continue
			}
			if _, err := os.Stat(binding.Path); errors.Is(err, os.ErrNotExist) && !game.Source.Reference {
				// The core can reuse a verified retained copy without original
				// import media. Its plan/worker still reject an unavailable source
				// when no retained artifact exists, before deleting old content.
				found = true
				continue
			}
			current, err := readCloudImport(ctx, game, binding.Path)
			if err != nil || !reflect.DeepEqual(current, binding) {
				return fmt.Errorf("the saved local import for %s is missing or changed; restore the original file or choose a new installation", game.Title)
			}
			found = true
		}
		if !found {
			return fmt.Errorf("the saved installation is missing a local import")
		}
	}
	return nil
}

func (g *cloudGuide) loadCheckpoint() (*cloudCheckpoint, error) {
	info, err := os.Lstat(g.checkpointPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4*1024*1024 {
		return nil, fmt.Errorf("saved onboarding checkpoint is unavailable or invalid")
	}
	file, err := os.Open(g.checkpointPath())
	if err != nil {
		return nil, fmt.Errorf("could not read saved onboarding")
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 4*1024*1024+1))
	decoder.DisallowUnknownFields()
	var cp cloudCheckpoint
	if decoder.Decode(&cp) != nil {
		return nil, fmt.Errorf("saved onboarding checkpoint is invalid")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF || cp.Version != 1 || cp.ID == "" || len(cp.Steps) > 1000 || len(cp.Imports) > 100 {
		return nil, fmt.Errorf("saved onboarding checkpoint is invalid")
	}
	if id, err := uuid.Parse(cp.ID); err != nil || id.String() != cp.ID || id == uuid.Nil {
		return nil, fmt.Errorf("saved onboarding identity is invalid")
	}
	if err = cp.Envelope.Validate(); err != nil {
		return nil, fmt.Errorf("saved suite signature or content identity is invalid; choose a reviewed installation plan")
	}
	normalized, err := library.NormalizeSetup(cp.Setup, g.dataDir)
	if err != nil || normalized.Paths != cp.Setup.Paths {
		return nil, fmt.Errorf("saved storage configuration is invalid")
	}
	seen := map[string]bool{}
	for i, step := range cp.Steps {
		if step.Name == "" || seen[step.Name] || step.Key != "onboard-"+cp.ID+"-"+strconv.Itoa(i) || step.Kind != "emulator_install" && step.Kind != "emulator_prepare" && step.Kind != "switch" {
			return nil, fmt.Errorf("saved operation identity is invalid")
		}
		seen[step.Name] = true
	}
	seen = map[string]bool{}
	imports := map[string]suiteplan.Game{}
	for _, game := range cp.Envelope.Plan.Games {
		if game.Source.Kind == "import" {
			imports[game.ID] = game
		}
	}
	if len(imports) != len(cp.Imports) {
		return nil, fmt.Errorf("saved local import selection is incomplete")
	}
	for _, binding := range cp.Imports {
		game, expected := imports[binding.GameID]
		sum, hashErr := hex.DecodeString(binding.SHA256)
		filename := game.Source.Filename
		if filename == "" {
			filename = filepath.Base(binding.Path)
		}
		if !expected || seen[binding.GameID] || !filepath.IsAbs(binding.Path) || hashErr != nil || len(sum) != sha256.Size || strings.ToLower(binding.SHA256) != binding.SHA256 || binding.Bytes <= 0 || binding.Bytes > 128*1024*1024*1024 || binding.Filename != filename || game.Source.SHA256 != "" && binding.SHA256 != game.Source.SHA256 || game.Source.Bytes != 0 && binding.Bytes != game.Source.Bytes {
			return nil, fmt.Errorf("saved local import is invalid")
		}
		seen[binding.GameID] = true
	}
	return &cp, nil
}
func (g *cloudGuide) saveCheckpoint(cp *cloudCheckpoint) error {
	return writeCloudJSON(g.checkpointPath(), cp)
}
func (g *cloudGuide) archiveCheckpoint(cp *cloudCheckpoint) error {
	directory := filepath.Join(g.dataDir, "onboarding-history")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	return writeCloudJSON(filepath.Join(directory, cp.ID+".json"), cp)
}
func writeCloudJSON(path string, value any) error {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("onboarding checkpoint destination is not a regular file")
	}
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode onboarding checkpoint")
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".onboarding-*")
	if err != nil {
		return fmt.Errorf("could not create onboarding checkpoint")
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(body)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return fmt.Errorf("could not write onboarding checkpoint")
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("could not replace onboarding checkpoint")
	}
	return nil
}
