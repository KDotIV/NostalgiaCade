using System.Collections.ObjectModel;
using System.Diagnostics;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using NostalgiaCade.Client;

namespace NostalgiaCade.Desktop;

public partial class MainViewModel : ObservableObject, IAsyncDisposable
{
    private readonly CoreSession _session;
    private readonly CancellationTokenSource _lifetime = new();
    private readonly bool _allowAutomaticSetup;
    private readonly Func<string, bool, CancellationToken, Task> _adminConsole;
    private bool _setupAttempted;
    private long _libraryRevision = -1;
    private DateTimeOffset _lastLibraryRefresh;
    private readonly Dictionary<string, GameCard> _cards = [];
    private LocalGame[] _allGames = [];
    private PlaySession? _currentSession;
    private LocalGame? _pendingGame;
    private string? _pendingSessionId;
    private DateTimeOffset? _stopRequestedAt;
    public ObservableCollection<Genre> Genres { get; } = [];
    public ObservableCollection<LocalGame> Games { get; } = [];
    public event EventHandler? GameEnded;
    public event EventHandler? ResumeRequested;

    [ObservableProperty] private string _connectionStatus = "Connecting to your cabinet…";
    [ObservableProperty] private string _error = "";
    [ObservableProperty] private bool _hasError;
    [ObservableProperty, NotifyCanExecuteChangedFor(nameof(PlayCommand))] private bool _isConnected;
    [ObservableProperty, NotifyCanExecuteChangedFor(nameof(PlayCommand))] private bool _setupRequired;
    [ObservableProperty, NotifyCanExecuteChangedFor(nameof(PlayCommand)), NotifyCanExecuteChangedFor(nameof(StopGameCommand))] private bool _isPlaying;
    [ObservableProperty, NotifyCanExecuteChangedFor(nameof(PlayCommand))] private LocalGame? _selectedGame;
    [ObservableProperty] private string _sessionDescription = "No game running";
    [ObservableProperty] private Genre? _selectedGenre;
    [ObservableProperty] private string _coreVersion = "—";
    [ObservableProperty] private string _databaseVersion = "—";
    [ObservableProperty] private string _platform = "—";
    [ObservableProperty] private int _localGameCount;
    [ObservableProperty] private string _returnControlHint = "Ctrl+Alt+Home · Return to NCade";
    [ObservableProperty] private string? _runningGenreId;
    [ObservableProperty, NotifyCanExecuteChangedFor(nameof(PlayCommand)), NotifyCanExecuteChangedFor(nameof(ChangeGameCommand)), NotifyCanExecuteChangedFor(nameof(StopGameCommand))] private bool _isStopping;
    [ObservableProperty] private bool _showSwitchConfirmation;
    [ObservableProperty] private string _switchDescription = "";
    [ObservableProperty] private bool _isAdminConsoleOpen;
    [ObservableProperty] private bool _isLaunching;
    public int RunningProcessId => _currentSession?.State == "running" && _currentSession.Purpose == "game" ? _currentSession.Pid : 0;

    public MainViewModel() : this(new CoreSession(
        Environment.GetEnvironmentVariable("NCADE_DATA_DIR")
            ?? (OperatingSystem.IsWindows() ? Environment.GetEnvironmentVariable("NCADE_DATA_DIR", EnvironmentVariableTarget.User) : null)
            ?? Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "NostalgiaCade"),
        Environment.GetEnvironmentVariable("NCADE_CORE_PATH") ?? Path.Combine(AppContext.BaseDirectory, "core", "ncade-core.exe")), automaticSetup: true) { }

    public MainViewModel(CoreSession session, Func<string, bool, CancellationToken, Task>? adminConsole = null, bool automaticSetup = false)
    { _session = session; _adminConsole = adminConsole ?? RunAdminConsoleAsync; _allowAutomaticSetup = automaticSetup; }
    public string DataDirectory => _session.DataDirectory;
    public string SelectedGenreName => SelectedGenre?.Name ?? "Your cabinet";
    public string SuiteTitle => SelectedGenre is null ? "NCADE LIBRARY" : $"{SelectedGenre.Name.ToUpperInvariant()} SUITE";
    public bool HasGames => Games.Count > 0;
    public bool EmptyLibrary => !HasGames;
    public GameCard? SelectedCard => SelectedGame is { } game ? _cards.GetValueOrDefault(game.Id) : null;
    public GameCard? PreviousCard => AdjacentCard(-1);
    public GameCard? NextCard => Games.Count > 2 ? AdjacentCard(1) : null;
    public bool HasPreviousCard => PreviousCard is not null;
    public bool HasNextCard => NextCard is not null;
    public string PositionLabel => SelectedGame is null ? "00 / 00" : $"{Games.IndexOf(SelectedGame) + 1:00} / {Games.Count:00}";
    public double SelectionProgress => SelectedGame is null ? 0 : 100.0 * (Games.IndexOf(SelectedGame) + 1) / Games.Count;
    public bool CanStart => !IsLaunching && !IsAdminConsoleOpen && (CanPlay() || CanChangeGame() || CanResumeSelected());
    public string StartLabel => CanStart ? "START" : "UNAVAILABLE";
    public string EmptyTitle => IsConnected ? "NO GAMES AVAILABLE" : "CONNECTING TO CABINET";
    public string EmptyMessage => IsAdminConsoleOpen ? "Cabinet setup is open in the administrator terminal." :
        SetupRequired ? "This cabinet is awaiting its first suite." : "The cabinet operator is preparing this collection.";
    private GameCard? AdjacentCard(int offset) => Games.Count > 1 && SelectedGame is { } game
        ? _cards.GetValueOrDefault(Games[(Games.IndexOf(game) + offset + Games.Count) % Games.Count].Id) : null;
    partial void OnSelectedGenreChanged(Genre? value) { OnPropertyChanged(nameof(SelectedGenreName)); OnPropertyChanged(nameof(SuiteTitle)); FilterGames(); }
    private void FilterGames()
    {
        var selectedId = SelectedGame?.Id;
        Games.Clear();
        foreach (var game in _allGames.Where(g => SelectedGenre is null || g.GenreId == SelectedGenre.Id)) Games.Add(game);
        SelectedGame = Games.FirstOrDefault(g => g.Id == selectedId) ?? Games.FirstOrDefault();
        OnPropertyChanged(nameof(HasGames)); OnPropertyChanged(nameof(EmptyLibrary));
        NotifySelection();
    }
    private void NotifySelection()
    {
        foreach (var name in new[] { nameof(SelectedCard), nameof(PreviousCard), nameof(NextCard), nameof(HasPreviousCard), nameof(HasNextCard), nameof(PositionLabel), nameof(SelectionProgress) }) OnPropertyChanged(name);
        PreviousGameCommand.NotifyCanExecuteChanged(); NextGameCommand.NotifyCanExecuteChanged(); NotifyStart();
        var visible = new[] { SelectedCard, PreviousCard, NextCard }.OfType<GameCard>().ToHashSet();
        foreach (var card in _cards.Values) { if (visible.Contains(card)) _ = card.LoadArtworkAsync(DataDirectory, _lifetime.Token); else card.UnloadArtwork(); }
    }
    private void NotifyStart() { OnPropertyChanged(nameof(CanStart)); OnPropertyChanged(nameof(StartLabel)); StartGameCommand.NotifyCanExecuteChanged(); }
    private bool CanBrowse() => Games.Count > 1 && !ShowSwitchConfirmation;
    [RelayCommand(CanExecute = nameof(CanBrowse))] private void PreviousGame() => Browse(-1);
    [RelayCommand(CanExecute = nameof(CanBrowse))] private void NextGame() => Browse(1);
    private void Browse(int offset) { if (!CanBrowse()) return; var index = SelectedGame is { } game ? Games.IndexOf(game) : 0; SelectedGame = Games[(index + offset + Games.Count) % Games.Count]; }
    private bool CanResumeSelected() => IsConnected && IsPlaying && !IsStopping && _currentSession?.Purpose == "game" && SelectedGame?.Id == _currentSession.GameId;
    [RelayCommand(CanExecute = nameof(CanStart))]
    private async Task StartGameAsync()
    {
        if (CanResumeSelected()) { ResumeGame(); return; }
        if (CanChangeGame()) { ChangeGame(); return; }
        if (CanPlay()) await PlayCommand.ExecuteAsync(null);
    }
    partial void OnIsConnectedChanged(bool value) { ChangeGameCommand.NotifyCanExecuteChanged(); NotifyStart(); OnPropertyChanged(nameof(EmptyTitle)); }
    partial void OnSetupRequiredChanged(bool value) { NotifyStart(); OnPropertyChanged(nameof(EmptyMessage)); }
    partial void OnIsStoppingChanged(bool value) => NotifyStart();
    partial void OnIsLaunchingChanged(bool value) => NotifyStart();
    partial void OnIsAdminConsoleOpenChanged(bool value) { NotifyStart(); OnPropertyChanged(nameof(EmptyMessage)); }
    partial void OnShowSwitchConfirmationChanged(bool value) { PreviousGameCommand.NotifyCanExecuteChanged(); NextGameCommand.NotifyCanExecuteChanged(); }

    [RelayCommand]
    private async Task RefreshAsync()
    {
        HasError = false;
        ConnectionStatus = "Checking your cabinet…";
        try
        {
            var connection = await _session.ConnectAsync(_lifetime.Token);
            var status = await connection.CallAsync<CoreStatus>("system.status", cancellationToken: _lifetime.Token);
            var genres = await connection.CallAsync<Genre[]>("catalog.genres", cancellationToken: _lifetime.Token);
            _allGames = await connection.CallAsync<LocalGame[]>("library.games", cancellationToken: _lifetime.Token);
            var previousCards = new Dictionary<string, GameCard>(_cards);
            _cards.Clear();
            foreach (var game in _allGames) {
                if (previousCards.Remove(game.Id, out var card) && card.Matches(game)) _cards[game.Id] = card;
                else { card?.Dispose(); _cards[game.Id] = new GameCard(game); }
            }
            foreach (var card in previousCards.Values) card.Dispose();
            var selectedId = status.ActiveGenreId;
            if (string.IsNullOrEmpty(selectedId)) selectedId = _allGames.FirstOrDefault()?.GenreId;
            Genres.Clear();
            foreach (var genre in genres) Genres.Add(genre);
            SelectedGenre = Genres.FirstOrDefault(g => g.Id == selectedId);
            CoreVersion = status.Version;
            DatabaseVersion = status.DatabaseVersion;
            Platform = status.Platform;
            LocalGameCount = status.LocalGameCount;
            _libraryRevision = status.LibraryRevision;
            _lastLibraryRefresh = DateTimeOffset.UtcNow;
            SetupRequired = status.SetupRequired;
            FilterGames();
            IsConnected = true;
            ConnectionStatus = "Cabinet connected";
            var state = await connection.CallAsync<PlaySession>("session.status", cancellationToken: _lifetime.Token);
            SetSession(state);
            if ((SetupRequired || !HasGames) && _allowAutomaticSetup && !_setupAttempted)
            {
                _setupAttempted = true;
                await OpenAdminConsoleAsync();
            }
        }
        catch (Exception e) when (e is IOException or InvalidDataException or TimeoutException or OperationCanceledException or CoreRpcException or System.Text.Json.JsonException)
        {
            IsConnected = false;
            HasError = true;
            Error = e is OperationCanceledException ? "The connection timed out. Try reconnecting." : e.Message;
            ConnectionStatus = "Core unavailable";
        }
    }

    [RelayCommand]
    private async Task OpenAdminConsoleAsync()
    {
        if (IsAdminConsoleOpen) return;
        IsAdminConsoleOpen = true;
        try
        {
            await _adminConsole(DataDirectory, SetupRequired || !HasGames, _lifetime.Token);
        }
        catch (Exception e) when (IsUserFacingFailure(e)) { ShowError(e); }
        finally { IsAdminConsoleOpen = false; }
        // Do not recursively enter Refresh while its initial onboarding is open.
        if (!RefreshCommand.IsRunning && !_lifetime.IsCancellationRequested) await RefreshCommand.ExecuteAsync(null);
    }
    private static async Task RunAdminConsoleAsync(string dataDirectory, bool onboard, CancellationToken cancellationToken)
    {
        var executable = Path.Combine(AppContext.BaseDirectory, "core", "ncade.exe");
        if (!File.Exists(executable)) throw new FileNotFoundException("The cabinet administrator terminal is missing from this installation.");
        var start = new ProcessStartInfo(executable) { UseShellExecute = false, CreateNoWindow = false };
        BuildCredentials.RemoveFrom(start);
        start.ArgumentList.Add("--data-dir"); start.ArgumentList.Add(dataDirectory); start.ArgumentList.Add("admin");
        if (onboard) start.ArgumentList.Add("--onboard");
        using var process = Process.Start(start) ?? throw new IOException("Could not open the administrator terminal.");
        await process.WaitForExitAsync(cancellationToken);
        if (process.ExitCode != 0) throw new IOException("Administrator setup did not complete.");
    }
    partial void OnIsPlayingChanged(bool value) { ChangeGameCommand.NotifyCanExecuteChanged(); NotifyStart(); }
    partial void OnSelectedGameChanged(LocalGame? value) { ChangeGameCommand.NotifyCanExecuteChanged(); NotifySelection(); }
    private bool CanPlay() => IsConnected && !SetupRequired && !IsPlaying && !IsStopping && !IsLaunching && SelectedGame is { Available: true };
    private bool CanStop() => IsPlaying && !IsStopping;
    private bool CanChangeGame() => IsConnected && !SetupRequired && IsPlaying && !IsStopping && _currentSession?.Purpose == "game" && SelectedGame is { Available: true } && SelectedGame.Id != _currentSession.GameId;
    [RelayCommand(CanExecute = nameof(CanChangeGame))]
    private void ChangeGame()
    {
        _pendingGame = SelectedGame;
        _pendingSessionId = _currentSession!.Id;
        SwitchDescription = $"End the current game and play {_pendingGame!.Title}? Save in the game first; unsaved progress may be lost.";
        ShowSwitchConfirmation = true;
    }
    [RelayCommand]
    private void CancelChangeGame()
    {
        _pendingGame = null; _pendingSessionId = null; ShowSwitchConfirmation = false;
        // A submitted close request cannot be undone. Cancel only the next launch.
        if (IsStopping) SessionDescription = "Next launch canceled. The current exit request is still pending.";
    }
    [RelayCommand]
    private async Task ConfirmChangeGameAsync()
    {
        if (!ShowSwitchConfirmation || _pendingGame is null || _pendingSessionId is null) return;
        ShowSwitchConfirmation = false;
        await RequestStopAsync(_pendingSessionId);
    }
    [RelayCommand]
    private void ResumeGame() => ResumeRequested?.Invoke(this, EventArgs.Empty);

    private async Task RequestStopAsync(string expectedId)
    {
        IsStopping = true;
        _stopRequestedAt = DateTimeOffset.UtcNow;
        try
        {
            var connection = await _session.ConnectAsync(_lifetime.Token);
            await connection.CallAsync<System.Text.Json.JsonElement>("session.stop", new { force = false, expectedSessionId = expectedId }, _lifetime.Token);
            SessionDescription = "Waiting for the game to close. If prompted, confirm exit in the emulator using Back to game.";
        }
        catch (Exception e) when (IsUserFacingFailure(e)) { ClearTransition(); ShowError(e); }
    }
    private void ClearTransition()
    {
        _pendingGame = null; _pendingSessionId = null; ShowSwitchConfirmation = false;
        IsStopping = false; _stopRequestedAt = null;
    }
    [RelayCommand(CanExecute = nameof(CanPlay))]
    private async Task PlayAsync()
    {
        var selected = SelectedGame;
        if (selected is null || !CanPlay()) return;
        IsLaunching = true;
        try
        {
            var connection = await _session.ConnectAsync(_lifetime.Token);
            var state = await connection.CallAsync<PlaySession>("session.launch", new { id = selected.Id }, _lifetime.Token);
            SetSession(state); SessionDescription = "Game running"; HasError = false;
            ResumeRequested?.Invoke(this, EventArgs.Empty);
        }
        catch (Exception e) when (IsUserFacingFailure(e)) { ShowError(e); }
        finally { IsLaunching = false; }
    }
    [RelayCommand(CanExecute = nameof(CanStop))]
    private async Task StopGameAsync()
    {
        CancelChangeGame();
        if (_currentSession is not null) await RequestStopAsync(_currentSession.Id);
    }
    private void SetSession(PlaySession state)
    {
        _currentSession = state;
        IsPlaying = state.State == "running";
        RunningGenreId = IsPlaying ? _allGames.FirstOrDefault(g => g.Id == state.GameId)?.GenreId : null;
        OnPropertyChanged(nameof(RunningProcessId));
        ChangeGameCommand.NotifyCanExecuteChanged();
        NotifyStart();
    }
    [RelayCommand]
    private async Task PollSessionAsync()
    {
        if (RefreshCommand.IsRunning || IsAdminConsoleOpen) return;
        if (!IsConnected) { await RefreshCommand.ExecuteAsync(null); return; }
        try
        {
            var connection = await _session.ConnectAsync(_lifetime.Token);
            var state = await connection.CallAsync<PlaySession>("session.status", cancellationToken: _lifetime.Token);
            var wasPlaying = IsPlaying;
            SetSession(state);
            if (_pendingGame is not null && _pendingSessionId != state.Id)
            {
                ClearTransition();
                ShowError(new IOException("The session changed. Select the next game again."));
            }
            if (IsStopping && state.State == "exited")
            {
                var next = state.ExitCode == 0 ? _pendingGame : null;
                ClearTransition();
                if (next is not null)
                {
                    var launched = await connection.CallAsync<PlaySession>("session.launch", new { id = next.Id }, _lifetime.Token);
                    SetSession(launched); SessionDescription = $"Playing {next.Title}"; HasError = false;
                    ResumeRequested?.Invoke(this, EventArgs.Empty);
                    return;
                }
                if (state.ExitCode != 0) ShowError(new IOException("The emulator exited unexpectedly. Select Play when ready; no replacement was launched."));
            }
            else if (IsStopping && (state.State != "running" || DateTimeOffset.UtcNow - _stopRequestedAt > TimeSpan.FromSeconds(60)))
            {
                ClearTransition();
                ShowError(new IOException("Game change stopped waiting. Check the emulator's exit prompt, then select a game again. No forced exit was used."));
            }
            if (!IsStopping) SessionDescription = state.State switch {
                "running" when state.Purpose == "configure" => "Emulator settings open",
                "running" when state.Purpose == "firmware" => "Firmware installer open",
                "running" => "Game running", "interrupted" => "Session needs operator attention", _ => "No game running" };
            if (wasPlaying && !IsPlaying) GameEnded?.Invoke(this, EventArgs.Empty);
            var status = await connection.CallAsync<CoreStatus>("system.status", cancellationToken: _lifetime.Token);
            if (_libraryRevision != status.LibraryRevision || SetupRequired != status.SetupRequired || DateTimeOffset.UtcNow - _lastLibraryRefresh > TimeSpan.FromSeconds(15)) await RefreshCommand.ExecuteAsync(null);
        }
        catch (Exception e) when (IsUserFacingFailure(e)) { ClearTransition(); IsConnected = false; ShowError(e); }
    }
    private static bool IsUserFacingFailure(Exception e) => e is IOException or InvalidDataException or TimeoutException or OperationCanceledException or CoreRpcException or System.Text.Json.JsonException or System.ComponentModel.Win32Exception;
    private void ShowError(Exception e) { HasError = true; Error = e is OperationCanceledException ? "The action was interrupted. Refresh to reconnect." : e.Message; }

    public async ValueTask DisposeAsync()
    {
        await _lifetime.CancelAsync();
        if (RefreshCommand.ExecutionTask is { } pending) await pending;
        ClearTransition();
        foreach (var command in new[] { PlayCommand, StopGameCommand, PollSessionCommand, OpenAdminConsoleCommand, ConfirmChangeGameCommand, StartGameCommand })
            if (command.ExecutionTask is { } work) await work;
        await _session.DisposeAsync();
        foreach (var card in _cards.Values) card.Dispose();
        _lifetime.Dispose();
    }
}
