using Avalonia;
using Avalonia.Controls;
using Avalonia.Media;

namespace NostalgiaCade.Desktop;

// A reusable, resolution-independent cut-corner frame; all content remains
// normal Avalonia controls with their own focus and automation semantics.
public sealed class MechFrame : Decorator
{
    public static readonly StyledProperty<IBrush?> BackgroundProperty = AvaloniaProperty.Register<MechFrame, IBrush?>(nameof(Background));
    public static readonly StyledProperty<IBrush?> BorderBrushProperty = AvaloniaProperty.Register<MechFrame, IBrush?>(nameof(BorderBrush));
    public static readonly StyledProperty<bool> HighlightProperty = AvaloniaProperty.Register<MechFrame, bool>(nameof(Highlight));
    public IBrush? Background { get => GetValue(BackgroundProperty); set => SetValue(BackgroundProperty, value); }
    public IBrush? BorderBrush { get => GetValue(BorderBrushProperty); set => SetValue(BorderBrushProperty, value); }
    public bool Highlight { get => GetValue(HighlightProperty); set => SetValue(HighlightProperty, value); }
    static MechFrame() => AffectsRender<MechFrame>(BackgroundProperty, BorderBrushProperty, HighlightProperty);
    private static StreamGeometry Outline(Size size, double inset)
    {
        var w = Math.Max(0, size.Width - inset);
        var h = Math.Max(0, size.Height - inset);
        var cut = Math.Min(18, Math.Min(w, h) / 4);
        var shape = new StreamGeometry();
        using var context = shape.Open();
        context.BeginFigure(new(inset + cut, inset), true);
        foreach (var point in new Point[] { new(w-cut,inset),new(w,inset+cut),new(w,h-cut),new(w-cut,h),new(inset+cut,h),new(inset,h-cut),new(inset,inset+cut) }) context.LineTo(point);
        context.EndFigure(true);
        return shape;
    }
    protected override void OnSizeChanged(SizeChangedEventArgs e) { base.OnSizeChanged(e); Clip = Outline(e.NewSize, 0); }
    public override void Render(DrawingContext context)
    {
        var shape = Outline(Bounds.Size, 2);
        context.DrawGeometry(Background, new Pen(BorderBrush, Highlight ? 2.5 : 1), shape);
        if (!Highlight) return;
        context.DrawGeometry(null, new Pen(new SolidColorBrush(Color.Parse("#3058E4D8")), 10), Outline(Bounds.Size, 6));
        var amber = new Pen(Brush.Parse("#FFAD45"), 4);
        var w = Bounds.Width; var h = Bounds.Height;
        foreach (var y in new[] { 8.0, h - 8 }) {
            context.DrawLine(amber, new(21,y),new(48,y));
            context.DrawLine(amber, new(w-48,y),new(w-21,y));
        }
    }
}
