using System.Globalization;
using System.Net.Http;
using System.Security.Cryptography;
using System.Text;
using Avalonia.Media.Imaging;
using CommunityToolkit.Mvvm.ComponentModel;
using NostalgiaCade.Client;

namespace NostalgiaCade.Desktop;

// Presentation only. Metadata arrives through IPC; cover images are an optional,
// bounded disk cache so browsing and launching never depend on the network.
public sealed partial class GameCard(LocalGame game) : ObservableObject, IDisposable
{
    private static readonly HttpClient Images = new(new HttpClientHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(8) };
    private bool _requested;
    private bool _disposed;
    private int _artworkVersion;
    private readonly string _fingerprint = System.Text.Json.JsonSerializer.Serialize(game);
    public bool Matches(LocalGame value) => _fingerprint == System.Text.Json.JsonSerializer.Serialize(value);
    private GameMetadata Details => game.Metadata ?? new();
    public string Title => game.Title;
    public string Console => Details.Platform.ToLowerInvariant() switch {
        "ps1" => "PlayStation", "ps2" => "PlayStation 2", "ps3" => "PlayStation 3",
        "gamecube" => "Nintendo GameCube", "wii" => "Nintendo Wii", "switch" => "Nintendo Switch",
        "" => "—", _ => Details.Platform };
    public string Emulator => game.EmulatorId.ToLowerInvariant() switch {
        "pcsx2" => "PCSX2", "rpcs3" => "RPCS3", "dolphin" => "Dolphin", "duckstation" => "DuckStation", "eden" => "Eden", _ => game.EmulatorId };
    public string ReleaseDate => DateOnly.TryParseExact(Details.ReleaseDate, "yyyy-MM-dd", CultureInfo.InvariantCulture, DateTimeStyles.None, out var date)
        ? date.ToString("dd MMM yyyy", CultureInfo.InvariantCulture).ToUpperInvariant() : Details.ReleaseYear > 0 ? Details.ReleaseYear.ToString(CultureInfo.InvariantCulture) : "—";
    public string Players => Details.PlayersMax switch { 0 => "—", 1 => "1 player", var count => $"Up to {count} players" };
    public string Online => Details.OnlineSupported switch { false => "Not supported", true => "Not configured", null => "Unknown" };
    public string OnlineNote => Details.OnlineSupported is true ? "Original game supports online play." : "";
    public bool HasOnlineNote => Details.OnlineSupported is true;
    public string PlatformLabel => Console == "—" ? Emulator : Console;
    [ObservableProperty, NotifyPropertyChangedFor(nameof(HasArtwork))] private Bitmap? _artwork;
    public bool HasArtwork => Artwork is not null;

    public async Task LoadArtworkAsync(string dataDirectory, CancellationToken cancellationToken)
    {
        if (_requested || _disposed) return;
        _requested = true;
        var version = _artworkVersion;
        if (!Uri.TryCreate(Details.ArtworkUrl, UriKind.Absolute, out var uri) || uri.Scheme != "https" || uri.UserInfo.Length != 0) return;
        try
        {
            var cache = Path.Combine(dataDirectory, "artwork");
            var filename = Convert.ToHexStringLower(SHA256.HashData(Encoding.UTF8.GetBytes(uri.AbsoluteUri))) + ".img";
            var path = Path.Combine(cache, filename);
            byte[] data;
            if (File.Exists(path) && new FileInfo(path).Length <= 8 * 1024 * 1024) data = await File.ReadAllBytesAsync(path, cancellationToken);
            else
            {
                using var response = await Images.GetAsync(uri, HttpCompletionOption.ResponseHeadersRead, cancellationToken);
                if (!response.IsSuccessStatusCode || response.Content.Headers.ContentLength > 8 * 1024 * 1024) return;
                await using var source = await response.Content.ReadAsStreamAsync(cancellationToken);
                using var buffer = new MemoryStream();
                var chunk = new byte[16384];
                int read;
                while ((read = await source.ReadAsync(chunk, cancellationToken)) != 0) {
                    if (buffer.Length + read > 8 * 1024 * 1024) return;
                    buffer.Write(chunk, 0, read);
                }
                data = buffer.ToArray();
            }
            using var input = new MemoryStream(data);
            var bitmap = Bitmap.DecodeToWidth(input, 800);
            if (_disposed || version != _artworkVersion || cancellationToken.IsCancellationRequested) { bitmap.Dispose(); return; }
            Artwork = bitmap;
            if (!File.Exists(path)) {
                Directory.CreateDirectory(cache);
                await File.WriteAllBytesAsync(path, data, cancellationToken);
                // Bound this optional cache without touching any game artifacts.
                foreach (var stale in new DirectoryInfo(cache).EnumerateFiles("*.img").OrderByDescending(f => f.LastWriteTimeUtc).Skip(100)) stale.Delete();
            }
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException or HttpRequestException or OperationCanceledException or ArgumentException or NotSupportedException or InvalidOperationException) { /* Native title cards remain usable offline or with damaged artwork. */ }
    }
    public void UnloadArtwork() { _artworkVersion++; _requested = false; var image = Artwork; Artwork = null; image?.Dispose(); }
    public void Dispose() { _disposed = true; UnloadArtwork(); }
}
