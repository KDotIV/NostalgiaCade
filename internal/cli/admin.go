package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/KdotIV/NostalgiaCade/internal/catalogclient"
	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/KdotIV/NostalgiaCade/internal/library"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

// The administrator terminal runs only explicit NCade commands. No shell text
// evaluation or database/API credentials are needed in the player desktop.
func addCatalogCommands(root *cobra.Command, ctx context.Context, input *terminalInput, out io.Writer, prompt func(string) (string, error)) func() (catalogclient.Credentials, error) {
	configure := func(baseURL string) (catalogclient.Credentials, error) {
		if baseURL == "" {
			var err error
			baseURL, err = prompt("Catalog API URL [" + catalogclient.DefaultURL + "]")
			if err != nil {
				return catalogclient.Credentials{}, err
			}
			if baseURL == "" {
				baseURL = catalogclient.DefaultURL
			}
		}
		restore, err := hideSecretInput(input.source)
		if err != nil {
			return catalogclient.Credentials{}, err
		}
		fmt.Fprint(out, "Operator API key (hidden): ")
		key, readErr := input.ReadString('\n')
		restore()
		fmt.Fprintln(out)
		if readErr != nil {
			return catalogclient.Credentials{}, fmt.Errorf("key entry canceled; credentials were not changed")
		}
		credentials, err := catalogclient.NewCredentials(baseURL, strings.TrimSpace(key))
		if err != nil {
			return catalogclient.Credentials{}, err
		}
		if err = credentials.Check(ctx); err != nil {
			return catalogclient.Credentials{}, err
		}
		if err = credentials.Save(); err != nil {
			return catalogclient.Credentials{}, err
		}
		fmt.Fprintln(out, "Catalog connection verified and encrypted for this Windows user. Future launches load it automatically.")
		if os.Getenv("NCADE_CATALOG_API_URL") != "" || os.Getenv("NCADE_CATALOG_API_TOKEN") != "" {
			fmt.Fprintln(out, "Environment overrides are still set; clear both NCADE_CATALOG_API_URL and NCADE_CATALOG_API_TOKEN to use the saved connection.")
		}
		return credentials, nil
	}
	api := &cobra.Command{Use: "api", Short: "Configure or verify the cabinet's catalog connection"}
	var baseURL string
	configureCommand := &cobra.Command{Use: "configure", Short: "Enter and securely save an operator key once", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		_, err := configure(baseURL)
		return err
	}}
	configureCommand.Flags().StringVar(&baseURL, "url", "", "Catalog API origin; key is entered at a hidden prompt")
	api.AddCommand(configureCommand, &cobra.Command{Use: "status", Short: "Verify saved catalog access without displaying the key", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		credentials, err := catalogclient.LoadCredentials(os.Getenv)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, credentials)
		if err = credentials.Check(ctx); err != nil {
			return err
		}
		fmt.Fprintln(out, "Catalog access verified.")
		return nil
	}})
	root.AddCommand(api)
	return func() (catalogclient.Credentials, error) {
		credentials, err := catalogclient.LoadCredentials(os.Getenv)
		if !errors.Is(err, catalogclient.ErrCredentialsMissing) {
			return credentials, err
		}
		fmt.Fprintln(out, "One-time catalog connection setup. Enter the operator key supplied by your NCade administrator.")
		return configure("")
	}
}

func addAdminCommands(root *cobra.Command, ctx context.Context, runtime *runtimeClient, input *terminalInput, out io.Writer, prompt func(string) (string, error), submit func(library.Request) error, access func() (catalogclient.Credentials, error)) {
	run := func(args ...string) error {
		return Run(ctx, append([]string{"--data-dir", runtime.dataDir}, args...), input, out)
	}
	fileWizard := func(path string) error {
		fmt.Fprintln(out, "NCADE / ONBOARDING")
		if path == "" {
			fmt.Fprintln(out, "1 / Storage")
			if err := run("setup", "--if-needed"); err != nil {
				return err
			}
			fmt.Fprintln(out, "\n2 / Choose a setup\nSupply an emulator-only setup JSON, suite manifest, or JSON exported by ncade-pilot --action plan.")
			var err error
			path, err = prompt("Setup/suite JSON path (q to cancel)")
			if err != nil {
				return err
			}
		}
		if path == "" || strings.EqualFold(path, "q") {
			return fmt.Errorf("onboarding canceled; existing collection is unchanged")
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 1024*1024+1))
		if err != nil {
			return err
		}
		if len(data) > 1024*1024 {
			return fmt.Errorf("suite bundle exceeds 1 MiB")
		}
		var bundle struct {
			Version            int                       `json:"version"`
			Mode               string                    `json:"mode"`
			Setup              *library.Setup            `json:"setup"`
			EmulatorIDs        []string                  `json:"emulatorIds"`
			ConfigureEmulators bool                      `json:"configureEmulators"`
			Firmware           []library.FirmwareRequest `json:"firmware"`
			Manifest           library.Manifest          `json:"manifest"`
			Emulators          emucatalog.Catalog        `json:"emulators"`
		}
		if err = json.Unmarshal(data, &bundle); err != nil {
			return fmt.Errorf("invalid suite JSON: %w", err)
		}
		emulatorsOnly := bundle.Mode == "emulators-only"
		if bundle.Mode != "" && !emulatorsOnly {
			return fmt.Errorf("unsupported onboarding mode %q", bundle.Mode)
		}
		if emulatorsOnly && (bundle.Version != 1 || len(bundle.Manifest.Games) != 0 || len(bundle.EmulatorIDs) == 0) {
			return fmt.Errorf("emulators-only setup requires version 1, emulatorIds and no game manifest")
		}
		if !emulatorsOnly && bundle.Manifest.Version == 0 {
			if err = json.Unmarshal(data, &bundle.Manifest); err != nil {
				return err
			}
		}
		if !emulatorsOnly && (bundle.Manifest.Version != 1 || len(bundle.Manifest.Games) == 0 || len(bundle.Manifest.Games) > 100) {
			return fmt.Errorf("suite requires a version 1 manifest with 1–100 games")
		}
		if len(bundle.Emulators.Packages) == 0 {
			fmt.Fprintln(out, "Fetching emulator releases from the catalog API...")
			credentials, accessErr := access()
			if accessErr != nil {
				return accessErr
			}
			bundle.Emulators, err = credentials.Emulators(ctx)
			if err != nil {
				return err
			}
		}
		if err = bundle.Emulators.Validate(); err != nil {
			return err
		}
		required := map[string]bool{}
		if emulatorsOnly {
			for _, id := range bundle.EmulatorIDs {
				found := false
				for _, pkg := range bundle.Emulators.Packages {
					if pkg.Slug == id {
						found = true
						break
					}
				}
				if !found {
					return fmt.Errorf("unknown emulator %q in setup", id)
				}
				required[id] = true
			}
		}
		for _, g := range bundle.Manifest.Games {
			required[g.EmulatorID] = true
		}
		for _, firmware := range bundle.Firmware {
			if !required[firmware.ID] {
				return fmt.Errorf("firmware emulator %q is not included in this setup", firmware.ID)
			}
			if firmware.ArtifactID != "" && (firmware.Path != "" || firmware.Download != nil) {
				return fmt.Errorf("firmware artifactId cannot be combined with a path or download")
			}
		}
		ids := make([]string, 0, len(required))
		for id := range required {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		if emulatorsOnly {
			fmt.Fprintln(out, "\nEmulator-only setup: existing games and active suite are preserved.")
		} else {
			fmt.Fprintf(out, "\nSuite: %s / %d games\n", bundle.Manifest.GenreID, len(bundle.Manifest.Games))
		}
		fmt.Fprintf(out, "Emulators: %s\n", strings.Join(ids, ", "))
		answer, err := prompt("Apply storage setup and install/prepare missing emulators? Type yes")
		if err != nil {
			return err
		}
		if !strings.EqualFold(answer, "yes") {
			return fmt.Errorf("onboarding canceled")
		}
		if bundle.Setup != nil {
			setup, err := library.NormalizeSetup(*bundle.Setup, runtime.dataDir)
			if err != nil {
				return err
			}
			var applied library.Setup
			if err = runtime.call(ctx, "setup.configure", setup, &applied); err != nil {
				return err
			}
		} else if err = run("setup", "--if-needed"); err != nil {
			return err
		}
		pending := []string{}
		var installed []library.InstalledEmulator
		if err = runtime.call(ctx, "emulators.installed", nil, &installed); err != nil {
			return err
		}
		present := map[string]bool{}
		for _, e := range installed {
			present[e.Slug] = true
		}
		for _, id := range ids {
			// Manually registered emulator profiles also satisfy installation.
			var registered library.ProfileStatus
			if runtime.call(ctx, "emulators.profile", library.ProfileRequest{ID: id}, &registered) == nil {
				present[id] = true
			}
			if !present[id] {
				found := false
				for _, pkg := range bundle.Emulators.Packages {
					if pkg.Slug == id {
						found = true
						if err = submit(library.Request{Key: uuid.NewString(), Kind: "emulator_install", Install: &library.EmulatorInstall{Package: pkg}}); err != nil {
							return err
						}
						break
					}
				}
				if !found {
					return fmt.Errorf("no emulator package for %s; register it with emulator add before retrying", id)
				}
			}
			var profile library.ProfileStatus
			if err = runtime.call(ctx, "emulators.profile", library.ProfileRequest{ID: id}, &profile); err != nil {
				return err
			}
			hasFirmware := false
			for _, firmware := range bundle.Firmware {
				if firmware.ID == id {
					hasFirmware = true
				}
			}
			if emulatorsOnly || hasFirmware {
				// Prepare is idempotent and creates every profile's storage/cache
				// directories before firmware import, including Dolphin's.
				if err = submit(library.Request{Key: uuid.NewString(), Kind: "emulator_prepare", Prepare: &library.ProfileRequest{ID: id}}); err != nil {
					return err
				}
			}
			for _, firmware := range bundle.Firmware {
				if firmware.ID != id {
					continue
				}
				if firmware.Kind == "ps3-pup" {
					var current library.ProfileStatus
					if runtime.call(ctx, "emulators.profile", library.ProfileRequest{ID: id}, &current) == nil && current.Ready {
						continue
					}
				}
				if firmware.ArtifactID != "" {
					fmt.Fprintf(out, "%s / %s: resolving catalog firmware\n", id, firmware.Kind)
					credentials, accessErr := access()
					if accessErr != nil {
						return accessErr
					}
					a, resolveErr := credentials.Firmware(ctx, firmware.ArtifactID)
					if resolveErr != nil {
						return resolveErr
					}
					firmware.Download = &library.FirmwareDownload{URL: a.URL, SHA256: a.SHA256, Bytes: a.Bytes, Format: a.Format}
				}
				if firmware.Download != nil && firmware.Kind == "ps3-pup" {
					if err = submit(library.Request{Key: uuid.NewString(), Kind: "firmware_import", Firmware: &firmware}); err != nil {
						return err
					}
					firmware.Path = filepath.Join(profile.Firmware, "PS3UPDAT.PUP")
					firmware.Download = nil
				}
				if firmware.Path == "" && firmware.Download == nil {
					firmware.Path, err = prompt(id + " / " + firmware.Kind + " source path (Enter to keep installed/skip)")
					if err != nil {
						return err
					}
				}
				if firmware.Path == "" && firmware.Download == nil {
					continue
				}
				if id == "rpcs3" && (firmware.Kind == "ps3-pup" || firmware.Kind == "ps3-flash" && strings.HasSuffix(strings.ToLower(firmware.Path), ".pup")) {
					if err = run("emulator", "configure", "--id", id, "--firmware", firmware.Path); err != nil {
						return err
					}
					if _, err = prompt("Complete RPCS3 firmware installation, close its window, then press Enter"); err != nil {
						return err
					}
					var installing library.Session
					if err = runtime.call(ctx, "session.status", nil, &installing); err != nil {
						return err
					}
					if installing.State == "running" {
						return fmt.Errorf("RPCS3 is still open; finish installation and close it before retrying")
					}
				} else if err = submit(library.Request{Key: uuid.NewString(), Kind: "firmware_import", Firmware: &firmware}); err != nil {
					return err
				}
			}
			if emulatorsOnly || hasFirmware {
				if err = runtime.call(ctx, "emulators.profile", library.ProfileRequest{ID: id}, &profile); err != nil {
					return err
				}
			}
			if emulatorsOnly && !bundle.ConfigureEmulators {
				if !profile.Ready {
					pending = append(pending, id+": "+strings.Join(profile.Missing, " "))
				}
				continue
			}
			if !profile.Ready {
				if err = run("emulator", "onboard", "--id", id); err != nil {
					return err
				}
				var configuration library.Session
				if err = runtime.call(ctx, "session.status", nil, &configuration); err != nil {
					return err
				}
				if configuration.State == "running" {
					if _, err = prompt("Finish configuration and close the emulator, then press Enter"); err != nil {
						return err
					}
					if err = runtime.call(ctx, "session.status", nil, &configuration); err != nil {
						return err
					}
					if configuration.State == "running" {
						return fmt.Errorf("the emulator is still open; close it before rerunning onboard")
					}
				}
				if err = runtime.call(ctx, "emulators.profile", library.ProfileRequest{ID: id}, &profile); err != nil {
					return err
				}
				if !profile.Ready {
					if emulatorsOnly {
						pending = append(pending, id+": "+strings.Join(profile.Missing, " "))
						continue
					}
					return fmt.Errorf("%s still needs configuration: %s. Finish emulator onboarding and rerun onboard", id, strings.Join(profile.Missing, " "))
				}
			}
		}
		if emulatorsOnly {
			fmt.Fprintln(out, "\nEmulator-only setup complete. No games were installed or removed; the active suite is unchanged.")
			for _, detail := range pending {
				fmt.Fprintln(out, "Pending firmware/configuration: "+detail)
			}
			fmt.Fprintln(out, "Use emulator onboard --id <id> for firmware and native settings. Type exit to return to NCade.")
			return nil
		}
		var session library.Session
		if err = runtime.call(ctx, "session.status", nil, &session); err != nil {
			return err
		}
		if session.State == "running" {
			if _, err = prompt("Close the emulator configuration window, then press Enter"); err != nil {
				return err
			}
		}
		fmt.Fprintln(out, "\n4 / Review the installation plan")
		var plan library.Plan
		if err = runtime.call(ctx, "library.plan", bundle.Manifest, &plan); err != nil {
			return err
		}
		if err = json.NewEncoder(out).Encode(plan); err != nil {
			return err
		}
		fmt.Fprintln(out, "This replaces the managed suite. Saves, firmware, emulator settings and local imports are preserved.")
		answer, err = prompt("Apply this suite? Type yes")
		if err != nil {
			return err
		}
		if !strings.EqualFold(answer, "yes") {
			return fmt.Errorf("suite activation canceled")
		}
		if err = submit(library.Request{Key: uuid.NewString(), Kind: "switch", Switch: &library.SwitchRequest{Manifest: bundle.Manifest, ExpectedRevision: plan.Revision}}); err != nil {
			return err
		}
		fmt.Fprintln(out, "\nSuite onboarding complete. Type exit to return to NCade.")
		return nil
	}
	var configPath string
	var resume bool
	wizard := func(path string) error {
		if path != "" {
			if resume {
				return fmt.Errorf("choose --config or --resume, not both")
			}
			return fileWizard(path)
		}
		credentials, err := access()
		if err != nil {
			return err
		}
		if strings.Contains(credentials.Source(), "administrator") {
			fmt.Fprintln(out, "Using the saved legacy administrator connection for compatibility. Run api configure to replace it with your supplied operator API key.")
		}
		guide := cloudGuide{dataDir: runtime.dataDir, call: runtime.call, prompt: prompt, out: out,
			nativeOnboard: func(id string) error { return run("emulator", "onboard", "--id", id) }}
		return guide.run(ctx, credentials, resume)
	}
	guide := &cobra.Command{Use: "onboard", Short: "Guide storage, emulators and optional suite installation", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error { return wizard(configPath) }}
	guide.Flags().StringVar(&configPath, "config", "", "Advanced/offline setup bundle or suite manifest JSON")
	guide.Flags().BoolVar(&resume, "resume", false, "Resume the saved backend suite installation without choosing a different release")
	root.AddCommand(guide)
	var onboard bool
	admin := &cobra.Command{Use: "admin", Short: "Interactive cabinet administrator terminal", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		fmt.Fprintln(out, "NCADE ADMINISTRATOR\nKeyboard access: Ctrl+Shift+F10\nCommands: onboard, api, help, paths, games, emulator, genre, operation, session\nType exit to return to the player screen.")
		if onboard {
			if err := wizard(""); err != nil {
				fmt.Fprintln(out, err)
			}
		}
		for {
			fmt.Fprint(out, "\nncade> ")
			line, err := input.ReadString('\n')
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			args, err := commandWords(strings.TrimSpace(line))
			if err != nil {
				fmt.Fprintln(out, err)
				continue
			}
			if len(args) == 0 {
				continue
			}
			if args[0] == "exit" || args[0] == "quit" {
				return nil
			}
			if args[0] == "admin" {
				fmt.Fprintln(out, "Already in the administrator terminal.")
				continue
			}
			if err = run(args...); err != nil {
				fmt.Fprintln(out, err)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}}
	admin.Flags().BoolVar(&onboard, "onboard", false, "Start with the first-run suite wizard")
	root.AddCommand(admin)
}

// Quoted Windows paths retain backslashes. No interpolation or shell operators.
func commandWords(line string) ([]string, error) {
	var words []string
	var word strings.Builder
	var quote rune
	active := false
	for _, r := range line {
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			active = true
		case ' ', '\t':
			if active {
				words = append(words, word.String())
				word.Reset()
				active = false
			}
		default:
			word.WriteRune(r)
			active = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("close the quoted argument before submitting")
	}
	if active {
		words = append(words, word.String())
	}
	return words, nil
}
