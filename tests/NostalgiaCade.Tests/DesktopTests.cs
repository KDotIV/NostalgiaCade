using Avalonia;
using Avalonia.Controls;
using Avalonia.Headless;
using Avalonia.Headless.XUnit;
using Avalonia.Input;
using Avalonia.Media.Imaging;
using Avalonia.Threading;
using System.Diagnostics;
using System.Security.Cryptography;
using System.Text.Json;
using NostalgiaCade.Client;
using NostalgiaCade.Desktop;
using Xunit;

[assembly: AvaloniaTestApplication(typeof(NostalgiaCade.Tests.TestAppBuilder))]

namespace NostalgiaCade.Tests;

public class TestAppBuilder
{
    public static AppBuilder BuildAvaloniaApp() => AppBuilder.Configure<App>()
        .UseSkia().WithInterFont()
        .UseHeadless(new AvaloniaHeadlessPlatformOptions { UseHeadlessDrawing = false });
}

public class DesktopTests
{
    [AvaloniaFact]
    public async Task LibraryLoadsFromRealCoreAndSupportsKeyboardNavigation()
    {
        var executable = Environment.GetEnvironmentVariable("NCADE_TEST_CORE_PATH");
        Assert.True(File.Exists(executable), "Run scripts/Test.ps1 to build and locate the Go core.");
        var testRoot = Path.Combine(Path.GetTempPath(), "NostalgiaCade-tests", Guid.NewGuid().ToString("N"));
        var directory = Path.Combine(testRoot,"state");
        var session = new CoreSession(directory, executable!);
        var adminRequests = 0;
        var adminClosed = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var viewModel = new MainViewModel(session, async (path, onboard, token) => {
            Assert.Equal(directory, path); Assert.False(onboard); adminRequests++;
            await adminClosed.Task.WaitAsync(token);
        });
        var window = new MainWindow(viewModel);
        var closed = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        window.Closed += (_, _) => closed.TrySetResult();
        try
        {
            var connection = await session.ConnectAsync();
            var paths = new { emulators=Path.Combine(testRoot,"emulators"),roms=Path.Combine(testRoot,"roms"),firmware=Path.Combine(testRoot,"firmware"),saves=Path.Combine(testRoot,"saves"),settings=Path.Combine(testRoot,"settings"),cache=Path.Combine(testRoot,"cache") };
            await connection.CallAsync<JsonElement>("setup.configure",new { paths, downloadHosts = Array.Empty<string>() });
            var emulatorPath=Path.Combine(paths.emulators,"Dolphin.exe");
            File.Copy(Path.Combine(Path.GetDirectoryName(executable)!,"ncade-test-emulator.exe"),emulatorPath);
            await connection.CallAsync<JsonElement>("emulators.register",new {id="dolphin",adapter="dolphin",executable=emulatorPath,version="test-fixture"});
            var source=Path.Combine(testRoot,"homebrew.dol");var bytes="UI test content"u8.ToArray();await File.WriteAllBytesAsync(source,bytes);
            var manifestPath = Path.Combine(testRoot, "suite with spaces.json");
            // Explicit offline catalog keeps the IPC/UI test independent of Azure.
            var offlineCatalog = JsonSerializer.Deserialize<JsonElement>(File.ReadAllText(Path.GetFullPath(Path.Combine(Path.GetDirectoryName(executable)!, "../../internal/emucatalog/windows.json"))));
            await File.WriteAllTextAsync(manifestPath, JsonSerializer.Serialize(new {emulators=offlineCatalog,manifest=new {version=1,id="ui-suite",genreId="fighting",games=new [] {new {id="sample",title="Local homebrew sample",emulatorId="dolphin",filename="homebrew.dol",sha256=Convert.ToHexStringLower(SHA256.HashData(bytes)),bytes=bytes.Length,metadata=new {platform="gamecube",releaseYear=2004,playersMin=1,playersMax=2,onlineSupported=false},source=new {kind="local",path=source}}}}}));
            // Exercise the actual operator terminal and wizard against this
            // isolated core, including a non-default --data-dir and quoted path.
            var transcript = await RunAdminAsync(executable!, directory, $"emulator onboard --id dolphin\nno\nonboard --config \"{manifestPath}\"\nyes\nyes\nexit\n");
            Assert.Contains("These locations use your selected storage roots", transcript);
            Assert.Contains("Suite onboarding complete", transcript);
            Assert.Equal("fighting", (await connection.CallAsync<CoreStatus>("system.status")).ActiveGenreId);
            var beforeSetup = await connection.CallAsync<LocalGame[]>("library.games");
            var emulatorOnlyPath = Path.Combine(testRoot, "emulators only.json");
            await File.WriteAllTextAsync(emulatorOnlyPath, JsonSerializer.Serialize(new {version=1,mode="emulators-only",emulators=offlineCatalog,setup=new {paths,downloadHosts=Array.Empty<string>()},emulatorIds=new [] {"dolphin"},configureEmulators=false}));
            transcript = await RunAdminAsync(executable!, directory, $"onboard --config \"{emulatorOnlyPath}\"\nyes\nexit\n");
            Assert.Contains("Emulator-only setup complete", transcript);
            Assert.Equal(beforeSetup.Select(g => g.Id), (await connection.CallAsync<LocalGame[]>("library.games")).Select(g => g.Id));
            Assert.Equal("fighting", (await connection.CallAsync<CoreStatus>("system.status")).ActiveGenreId);
            foreach (var profileRoot in new[] {paths.settings,paths.saves,paths.firmware,paths.cache})
                Assert.True(Directory.Exists(Path.Combine(profileRoot, "dolphin")));
            window.Show();
            await viewModel.RefreshCommand.ExecutionTask!.WaitAsync(TimeSpan.FromSeconds(20));
            Dispatcher.UIThread.RunJobs();
            Assert.False(viewModel.HasError, viewModel.Error);
            Assert.True(viewModel.IsConnected);
            Assert.Equal(5, viewModel.Genres.Count);
            Assert.Null(window.FindControl<ListBox>("GenreList"));
            Assert.Null(window.FindControl<Button>("SystemButton"));
            Assert.Equal("Fighting", viewModel.SelectedGenreName);
            Assert.Single(viewModel.Games);
            Assert.True(viewModel.PlayCommand.CanExecute(null));
            Assert.Equal("START", viewModel.StartLabel);
            Assert.Equal("Nintendo GameCube", viewModel.SelectedCard!.Console);
            Assert.Equal("2004", viewModel.SelectedCard.ReleaseDate);
            Assert.Equal("Up to 2 players", viewModel.SelectedCard.Players);
            Assert.Equal("Not supported", viewModel.SelectedCard.Online);
            Assert.False(viewModel.NextGameCommand.CanExecute(null));
            Capture(window, "library.png");

            window.KeyPress(Key.F11, RawInputModifiers.None, PhysicalKey.F11, null);
            window.KeyRelease(Key.F11, RawInputModifiers.None, PhysicalKey.F11, null);
            Assert.Equal(WindowState.FullScreen, window.WindowState);

            // Exercise a real process transition, including cancellation and a
            // stale operator request. The second launch must wait for exit.
            var operation = await connection.CallAsync<JsonElement>("operations.submit", new { key="ui-import-second", kind="import", import=new {genreId="fighting", reference=false, entry=new {id="second", title="Second local sample", emulatorId="dolphin", filename="homebrew.dol", sha256=Convert.ToHexStringLower(SHA256.HashData(bytes)), bytes=bytes.Length, source=new {kind="local",path=source}}}});
            using var transitionDeadline = new CancellationTokenSource(TimeSpan.FromSeconds(30));
            while (operation.GetProperty("state").GetString() is "pending" or "running")
            {
                await Task.Delay(50, transitionDeadline.Token);
                operation = await connection.CallAsync<JsonElement>("operations.get", new {id=operation.GetProperty("id").GetString()}, transitionDeadline.Token);
            }
            Assert.Equal("completed", operation.GetProperty("state").GetString());
            await viewModel.RefreshCommand.ExecuteAsync(null);
            var firstGame = viewModel.Games.First(g => g.Title == "Local homebrew sample");
            var nextGame = viewModel.Games.First(g => g.Title == "Second local sample");
            viewModel.SelectedGame = firstGame;
            window.KeyPress(Key.Right, RawInputModifiers.None, PhysicalKey.ArrowRight, null);
            window.KeyRelease(Key.Right, RawInputModifiers.None, PhysicalKey.ArrowRight, null);
            Assert.Equal(nextGame.Id, viewModel.SelectedGame!.Id);
            Assert.Equal("Fighting", viewModel.SelectedGenreName); // directions never switch suites
            Assert.Equal("02 / 02", viewModel.PositionLabel);
            window.KeyPress(Key.Right, RawInputModifiers.None, PhysicalKey.ArrowRight, null);
            window.KeyRelease(Key.Right, RawInputModifiers.None, PhysicalKey.ArrowRight, null);
            Assert.Equal(firstGame.Id, viewModel.SelectedGame!.Id); // wraps
            operation = await connection.CallAsync<JsonElement>("operations.submit", new { key="ui-import-third", kind="import", import=new {genreId="fighting", reference=false, entry=new {id="third", title="Third local sample", emulatorId="dolphin", filename="homebrew.dol", sha256=Convert.ToHexStringLower(SHA256.HashData(bytes)), bytes=bytes.Length, source=new {kind="local",path=source}}}});
            while (operation.GetProperty("state").GetString() is "pending" or "running")
            {
                await Task.Delay(50, transitionDeadline.Token);
                operation = await connection.CallAsync<JsonElement>("operations.get", new {id=operation.GetProperty("id").GetString()}, transitionDeadline.Token);
            }
            Assert.Equal("completed", operation.GetProperty("state").GetString());
            await viewModel.RefreshCommand.ExecuteAsync(null);
            Assert.NotNull(viewModel.PreviousCard);
            Assert.NotNull(viewModel.NextCard);
            Assert.NotSame(viewModel.PreviousCard, viewModel.NextCard);
            Capture(window, "carousel.png");
            viewModel.IsConnected = false;
            Assert.Equal("UNAVAILABLE", viewModel.StartLabel);
            Assert.False(window.FindControl<Button>("StartButton")!.IsEffectivelyEnabled);
            Capture(window, "unavailable.png");
            viewModel.IsConnected = true;
            window.KeyPress(Key.F10, RawInputModifiers.Control, PhysicalKey.F10, null);
            window.KeyRelease(Key.F10, RawInputModifiers.Control, PhysicalKey.F10, null);
            Assert.Equal(0, adminRequests);
            window.KeyPress(Key.F10, RawInputModifiers.Control | RawInputModifiers.Shift, PhysicalKey.F10, null);
            window.KeyRelease(Key.F10, RawInputModifiers.Control | RawInputModifiers.Shift, PhysicalKey.F10, null);
            Assert.Equal(1, adminRequests);
            Assert.False(viewModel.CanStart);
            adminClosed.SetResult();
            await viewModel.OpenAdminConsoleCommand.ExecutionTask!;
            await viewModel.StartGameCommand.ExecuteAsync(null);
            Assert.False(viewModel.HasError, viewModel.Error);
            var running = await connection.CallAsync<PlaySession>("session.status");
            var fixtureReady = Path.Combine(paths.settings, "dolphin", "fixture-ready");
            while (!File.Exists(fixtureReady)) await Task.Delay(50, transitionDeadline.Token);
            await Assert.ThrowsAsync<CoreRpcException>(() => connection.CallAsync<JsonElement>("session.stop", new {force=false,expectedSessionId="stale-session"}));
            Assert.Equal(running.Id, (await connection.CallAsync<PlaySession>("session.status")).Id);
            viewModel.SelectedGame = nextGame;
            viewModel.ChangeGameCommand.Execute(null);
            Assert.True(viewModel.ShowSwitchConfirmation);
            viewModel.CancelChangeGameCommand.Execute(null);
            Assert.False(viewModel.ShowSwitchConfirmation);
            Assert.True(viewModel.IsPlaying);
            viewModel.ChangeGameCommand.Execute(null);
            window.WindowState = WindowState.Normal;
            Dispatcher.UIThread.RunJobs();
            Capture(window, "change-game.png");
            File.Delete(fixtureReady);
            await viewModel.ConfirmChangeGameCommand.ExecuteAsync(null);
            viewModel.SelectedGame = firstGame; // browsing cannot change the confirmed target
            PlaySession replacement;
            do
            {
                await Task.Delay(50, transitionDeadline.Token);
                await viewModel.PollSessionCommand.ExecuteAsync(null);
                replacement = await connection.CallAsync<PlaySession>("session.status");
            } while (replacement.Id == running.Id);
            Assert.Equal(nextGame.Id, replacement.GameId);
            Assert.Equal("running", replacement.State);
            Assert.False(viewModel.IsStopping);
            Assert.False(viewModel.HasError, viewModel.Error);
            while (!File.Exists(fixtureReady)) await Task.Delay(50, transitionDeadline.Token);
            await viewModel.StopGameCommand.ExecuteAsync(null);
            do { await Task.Delay(50, transitionDeadline.Token); await viewModel.PollSessionCommand.ExecuteAsync(null); } while (viewModel.IsPlaying);
            Assert.Equal("shared save survives", await File.ReadAllTextAsync(Path.Combine(paths.saves,"dolphin","Wii","fixture-save.txt")));
        }
        finally
        {
            window.Close();
            await closed.Task.WaitAsync(TimeSpan.FromSeconds(10));
            if (Directory.Exists(testRoot)) Directory.Delete(testRoot, recursive: true);
        }
    }

    [AvaloniaFact]
    public async Task FirstRunOpensSuiteWizardOnceAndKeepsMissingMetadataUnknown()
    {
        var executable = Environment.GetEnvironmentVariable("NCADE_TEST_CORE_PATH");
        Assert.True(File.Exists(executable));
        var directory = Path.Combine(Path.GetTempPath(), "NostalgiaCade-tests", Guid.NewGuid().ToString("N"));
        var requests = 0;
        await using (var model = new MainViewModel(new CoreSession(directory, executable!), (path, onboard, _) => {
            Assert.Equal(directory, path); Assert.True(onboard); requests++; return Task.CompletedTask;
        }, automaticSetup: true)) {
            await model.RefreshCommand.ExecuteAsync(null);
            Assert.True(model.SetupRequired);
            Assert.True(model.EmptyLibrary);
            Assert.Equal("UNAVAILABLE", model.StartLabel);
            await model.RefreshCommand.ExecuteAsync(null);
            Assert.Equal(1, requests);
        }
        Directory.Delete(directory, true);
        using var card = new GameCard(new LocalGame("test", "Unknown title", "", "racing", "dolphin", "external", "local", "", 0, ""));
        Assert.Equal("—", card.ReleaseDate); Assert.Equal("—", card.Players); Assert.Equal("Unknown", card.Online);
        Assert.Equal("—", card.Console); // Dolphin alone cannot identify Wii versus GameCube.
    }

    private static async Task<string> RunAdminAsync(string coreExecutable, string dataDirectory, string input)
    {
        var start = new ProcessStartInfo(Path.Combine(Path.GetDirectoryName(coreExecutable)!, "ncade.exe")) {
            UseShellExecute = false, CreateNoWindow = true, RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true
        };
        foreach (var argument in new[] { "--data-dir", dataDirectory, "admin" }) start.ArgumentList.Add(argument);
        using var process = Process.Start(start)!;
        using var deadline = new CancellationTokenSource(TimeSpan.FromSeconds(30));
        var output = process.StandardOutput.ReadToEndAsync(deadline.Token);
        var errors = process.StandardError.ReadToEndAsync(deadline.Token);
        try {
            await process.StandardInput.WriteAsync(input);
            process.StandardInput.Close();
            await process.WaitForExitAsync(deadline.Token);
            Assert.Equal(0, process.ExitCode);
            Assert.Empty(await errors);
            return await output;
        }
        finally {
            if (!process.HasExited) { process.Kill(); await process.WaitForExitAsync(); }
        }
    }

    private static void Capture(Window window, string name)
    {
        using var frame = window.CaptureRenderedFrame();
        Assert.NotNull(frame);
        Assert.True(frame.PixelSize.Width >= 920);
        if (Environment.GetEnvironmentVariable("NCADE_TEST_SCREENSHOTS") is { Length: > 0 } directory)
        {
            Directory.CreateDirectory(directory);
            frame.Save(Path.Combine(directory, name), new PngBitmapEncoderOptions());
        }
    }
}
