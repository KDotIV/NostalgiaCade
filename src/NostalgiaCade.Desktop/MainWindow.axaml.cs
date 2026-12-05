using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Interactivity;
using Avalonia.Threading;

namespace NostalgiaCade.Desktop;

public partial class MainWindow : Window
{
    private readonly MainViewModel _viewModel;
    private bool _canClose;
    private bool _closing;
    private CabinetInput? _cabinetInput;
    private CabinetControls _controls = new();
    private WindowState _libraryWindowState = WindowState.Normal;

    public MainWindow() : this(new MainViewModel()) { }

    public MainWindow(MainViewModel viewModel)
    {
        _viewModel = viewModel;
        InitializeComponent();
        DataContext = _viewModel;
        var sessionTimer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(2) };
        sessionTimer.Tick += async (_, _) => { if (!_closing && !_viewModel.PollSessionCommand.IsRunning && !_viewModel.RefreshCommand.IsRunning) await _viewModel.PollSessionCommand.ExecuteAsync(null); };
        _viewModel.GameEnded += (_, _) => ReturnToLibrary();
        _viewModel.ResumeRequested += (_, _) => { _libraryWindowState = WindowState; WindowState = WindowState.Minimized; };
        _viewModel.PropertyChanged += (_, args) => {
            if (args.PropertyName == nameof(MainViewModel.RunningGenreId) && _cabinetInput is not null)
                _viewModel.ReturnControlHint = _cabinetInput.Configure(_controls.ForGenre(_viewModel.RunningGenreId));
            if (args.PropertyName == nameof(MainViewModel.ShowSwitchConfirmation))
                Dispatcher.UIThread.Post(() => {
                    if (_viewModel.ShowSwitchConfirmation) this.FindControl<Button>("CancelSwitchButton")?.Focus();
                    else this.FindControl<Button>("StartButton")?.Focus();
                });
        };
        AddHandler(KeyDownEvent, (_, args) =>
        {
            if (args.Key == Key.F10 && args.KeyModifiers == (KeyModifiers.Control | KeyModifiers.Shift)) {
                _viewModel.OpenAdminConsoleCommand.Execute(null); args.Handled = true; return;
            }
            if (args.Key == Key.F11 && args.KeyModifiers == KeyModifiers.None) {
                WindowState = WindowState == WindowState.FullScreen ? WindowState.Normal : WindowState.FullScreen;
                args.Handled = true; return;
            }
            if (args.KeyModifiers != KeyModifiers.None) return;
            if (args.Key == Key.Escape) { NavigateLibrary(CabinetMenuAction.Back); args.Handled = true; }
            else if (args.Key is Key.Left or Key.Right) { NavigateLibrary(args.Key == Key.Left ? CabinetMenuAction.Left : CabinetMenuAction.Right); args.Handled = true; }
            else if (args.Key == Key.Enter && !_viewModel.ShowSwitchConfirmation && args.Source is not Button) { NavigateLibrary(CabinetMenuAction.Accept); args.Handled = true; }
        }, RoutingStrategies.Tunnel);
        Opened += async (_, _) => {
            string? controlsError = null;
            try { _controls = CabinetControls.Load(_viewModel.DataDirectory); }
            catch (Exception e) when (e is IOException or InvalidDataException or UnauthorizedAccessException or System.Text.Json.JsonException) {
                controlsError = $"Cabinet controls could not be loaded; default bindings are active: {e.Message}";
            }
            _cabinetInput = new CabinetInput(this, ReturnToLibrary, () => _viewModel.RunningProcessId, NavigateLibrary, () => _viewModel.OpenAdminConsoleCommand.Execute(null));
            _viewModel.ReturnControlHint = _cabinetInput.Configure(_controls.Default);
            await _viewModel.RefreshCommand.ExecuteAsync(null);
            this.FindControl<Button>("StartButton")?.Focus();
            if (controlsError is not null) { _viewModel.HasError = true; _viewModel.Error = controlsError; }
            if (!_closing) sessionTimer.Start();
        };
        Closing += async (_, args) =>
        {
            if (_canClose) return;
            args.Cancel = true;
            if (_closing) return;
            _closing = true;
            _cabinetInput?.Dispose();
            sessionTimer.Stop();
            IsEnabled = false;
            await _viewModel.DisposeAsync();
            _canClose = true;
            Close();
        };
    }

    private void ReturnToLibrary()
    {
        if (_closing) return;
        if (WindowState == WindowState.Minimized) WindowState = _libraryWindowState;
        Show(); Activate();
        this.FindControl<Button>("StartButton")?.Focus();
    }

    private void NavigateLibrary(CabinetMenuAction action)
    {
        if (_closing || _viewModel.IsAdminConsoleOpen) return;
        if (action == CabinetMenuAction.Back)
        {
            if (_viewModel.ShowSwitchConfirmation || _viewModel.IsStopping) _viewModel.CancelChangeGameCommand.Execute(null);
            else if (_viewModel.IsPlaying) _viewModel.ResumeGameCommand.Execute(null);
            return;
        }
        if (action == CabinetMenuAction.Accept)
        {
            System.Windows.Input.ICommand command = _viewModel.ShowSwitchConfirmation ?
                this.FindControl<Button>("ConfirmSwitchButton")!.IsFocused ? _viewModel.ConfirmChangeGameCommand : _viewModel.CancelChangeGameCommand : _viewModel.StartGameCommand;
            if (command.CanExecute(null)) command.Execute(null);
            return;
        }
        if (_viewModel.ShowSwitchConfirmation) {
            this.FindControl<Button>(action is CabinetMenuAction.Right or CabinetMenuAction.Down ? "ConfirmSwitchButton" : "CancelSwitchButton")?.Focus(); return;
        }
        var browse = action is CabinetMenuAction.Right or CabinetMenuAction.Down ? _viewModel.NextGameCommand : _viewModel.PreviousGameCommand;
        if (browse.CanExecute(null)) browse.Execute(null);
    }
}
