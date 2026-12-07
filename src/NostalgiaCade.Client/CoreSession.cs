using System.Diagnostics;
using System.Text.Json;

namespace NostalgiaCade.Client;

/// <summary>Discovers a running core or starts the bundled executable. Reconnect
/// never terminates an unrelated process or trusts the endpoint's PID for kills.</summary>
public sealed class CoreSession(string dataDirectory, string executablePath) : IAsyncDisposable
{
    private static readonly JsonSerializerOptions Json = new(JsonSerializerDefaults.Web);
    private readonly SemaphoreSlim _connectGate = new(1, 1);
    private Process? _ownedProcess;
    private int? _connectedProcessId;
    private CoreConnection? _connection;
    private string? _startupError;
    private bool _desktopAttached;
    private bool _disposed;

    public string DataDirectory { get; } = Path.GetFullPath(dataDirectory);

    public async Task<CoreConnection> ConnectAsync(CancellationToken cancellationToken = default)
    {
        await _connectGate.WaitAsync(cancellationToken);
        try
        {
            ObjectDisposedException.ThrowIf(_disposed, this);
            if (_connection is not null)
            {
                try { await _connection.CallAsync<CoreStatus>("system.status", cancellationToken: cancellationToken); return _connection; }
                catch (Exception e) when (IsConnectionFailure(e)) { await _connection.DisposeAsync(); _connection = null; }
            }
            Directory.CreateDirectory(DataDirectory);
            var discovered = await TryDiscoverAsync(cancellationToken);
            if (discovered is not null) return _connection = discovered;
            cancellationToken.ThrowIfCancellationRequested();
            if (!File.Exists(executablePath)) throw new FileNotFoundException("The Go core executable is missing. Run scripts/Build.ps1 first.", executablePath);

            if (_ownedProcess is null || _ownedProcess.HasExited)
            {
                _ownedProcess?.Dispose();
                var start = new ProcessStartInfo(Path.GetFullPath(executablePath))
                {
                    UseShellExecute = false, CreateNoWindow = true, RedirectStandardError = true
                };
                start.ArgumentList.Add("--data-dir");
                start.Environment.Remove("NCADE_POSTGRES_DSN");
                start.Environment.Remove("NCADE_TEST_POSTGRES_DSN");
                start.Environment.Remove("NCADE_ADMIN_TOKEN");
                start.Environment.Remove("NCADE_ADMIN_SUBJECT");
                start.Environment.Remove("NCADE_DRIVE_SERVICE_ACCOUNT_JSON");
                start.Environment.Remove("NCADE_DOWNLOAD_SIGNING_KEY");
                start.Environment.Remove("NCADE_CATALOG_API_TOKEN");
                start.Environment.Remove("NCADE_OPERATOR_TOKEN");
                BuildCredentials.RemoveFrom(start);
                start.ArgumentList.Add(DataDirectory);
                _startupError = null;
                _ownedProcess = new Process { StartInfo = start };
                _ownedProcess.ErrorDataReceived += (_, args) => { if (args.Data is not null) _startupError = args.Data; };
                _ownedProcess.Start();
                _ownedProcess.BeginErrorReadLine();
            }

            using var startup = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
            startup.CancelAfter(TimeSpan.FromSeconds(15));
            while (!startup.IsCancellationRequested)
            {
                discovered = await TryDiscoverAsync(startup.Token);
                if (discovered is not null) return _connection = discovered;
                if (_ownedProcess.HasExited)
                    throw new IOException("The Go core could not start. " + (_startupError ?? "Check data-directory access."));
                await Task.Delay(100, startup.Token);
            }
            throw new TimeoutException("The local core did not become ready in time.");
        }
        finally { _connectGate.Release(); }
    }

    private async Task<CoreConnection?> TryDiscoverAsync(CancellationToken cancellationToken)
    {
        var path = Path.Combine(DataDirectory, "core-endpoint.json");
        if (!File.Exists(path)) return null;
        try
        {
            // Endpoint files are tiny and read from our own data directory.
            if (new FileInfo(path).Length > 4096) throw new InvalidDataException("Invalid core endpoint file.");
            var endpoint = JsonSerializer.Deserialize<CoreEndpoint>(await File.ReadAllTextAsync(path, cancellationToken), Json)
                ?? throw new InvalidDataException("Empty core endpoint file.");
            if (endpoint.ProtocolVersion != CoreConnection.ProtocolVersion)
                throw new CoreRpcException(-32001, "A different core version is running. Close it before updating the desktop.");
            var connection = await CoreConnection.ConnectAsync(endpoint.PipeName, cancellationToken);
            try
            {
                await connection.CallAsync<JsonElement>("system.desktop.attach", cancellationToken: cancellationToken);
                _desktopAttached = true;
            }
            catch (CoreRpcException e) when (e.Code == -32601) { _desktopAttached = false; } // Older core: retain ownership-based shutdown.
            catch { await connection.DisposeAsync(); throw; }
            _connectedProcessId = endpoint.ProcessId;
            return connection;
        }
        catch (Exception e) when (e is IOException or InvalidDataException or TimeoutException or JsonException) { return null; }
    }

    private static bool IsConnectionFailure(Exception e) => e is IOException or InvalidDataException or JsonException or TimeoutException or ObjectDisposedException or OperationCanceledException;

    public async ValueTask DisposeAsync()
    {
        await _connectGate.WaitAsync();
        try
        {
            if (_disposed) return;
            _disposed = true;
            var canWait = false;
            // This handle is used only to await exit, never to terminate a PID
            // read from discovery. The core decides whether it is safe to stop.
            Process? connected = null;
            if (_connectedProcessId is { } pid)
            {
                try { connected = Process.GetProcessById(pid); }
                catch (ArgumentException) { }
            }
            try
            {
                if (_connection is not null)
                {
                    try
                    {
                        if (_desktopAttached)
                        {
                            var result = await _connection.CallAsync<JsonElement>("system.desktop.detach");
                            canWait = result.GetProperty("shutdown").GetBoolean();
                        }
                        else if (_ownedProcess is { HasExited: false } && _connectedProcessId == _ownedProcess.Id)
                        {
                            await _connection.CallAsync<JsonElement>("system.shutdown");
                            canWait = true;
                        }
                    }
                    catch (CoreRpcException) { } // Keep active games/operations alive.
                    catch (Exception e) when (IsConnectionFailure(e)) { canWait = _desktopAttached; }
                    finally { await _connection.DisposeAsync(); }
                }
                if (canWait && connected is not null)
                {
                    using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(3));
                    try { await connected.WaitForExitAsync(timeout.Token); }
                    catch (Exception e) when (e is OperationCanceledException or InvalidOperationException) { }
                }
            }
            finally { connected?.Dispose(); _ownedProcess?.Dispose(); }
        }
        finally { _connectGate.Release(); }
    }
}
