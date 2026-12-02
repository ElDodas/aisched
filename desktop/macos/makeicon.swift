// Genera el icono de la aplicación: cuadrado redondeado con degradado y un indicador de
// aguja encima. Se ejecuta en la compilación (`make icon`), así no hay binarios en el repo.
import AppKit

let out = CommandLine.arguments.count > 1 ? CommandLine.arguments[1] : "icon.iconset"
try? FileManager.default.createDirectory(atPath: out, withIntermediateDirectories: true)

func draw(_ size: Int) -> Data? {
    let s = CGFloat(size)
    // Se dibuja en un mapa de bits propio: un proceso sin interfaz no tiene ventana donde
    // enfocar, así que NSImage.lockFocus no sirve aquí.
    guard let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: size,
                                     bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true,
                                     isPlanar: false, colorSpaceName: .deviceRGB,
                                     bytesPerRow: 0, bitsPerPixel: 0),
          let ctx = NSGraphicsContext(bitmapImageRep: rep) else { return nil }
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = ctx
    defer { NSGraphicsContext.restoreGraphicsState() }

    // Fondo: el margen que usan los iconos de macOS, con degradado índigo.
    let inset = s * 0.055
    let rect = NSRect(x: inset, y: inset, width: s - inset * 2, height: s - inset * 2)
    let path = NSBezierPath(roundedRect: rect, xRadius: s * 0.225, yRadius: s * 0.225)
    NSGradient(starting: NSColor(srgbRed: 0.36, green: 0.42, blue: 0.95, alpha: 1),
               ending: NSColor(srgbRed: 0.18, green: 0.21, blue: 0.56, alpha: 1))?
        .draw(in: path, angle: -90)

    // Indicador de aguja, en blanco, centrado.
    let cfg = NSImage.SymbolConfiguration(pointSize: s * 0.52, weight: .semibold)
        .applying(NSImage.SymbolConfiguration(paletteColors: [.white]))
    if let sym = NSImage(systemSymbolName: "gauge.with.dots.needle.67percent",
                         accessibilityDescription: nil)?.withSymbolConfiguration(cfg) {
        let z = sym.size
        sym.draw(in: NSRect(x: (s - z.width) / 2, y: (s - z.height) / 2, width: z.width, height: z.height))
    }
    ctx.flushGraphics()
    return rep.representation(using: .png, properties: [:])
}

for (size, name) in [(16, "icon_16x16"), (32, "icon_16x16@2x"), (32, "icon_32x32"),
                     (64, "icon_32x32@2x"), (128, "icon_128x128"), (256, "icon_128x128@2x"),
                     (256, "icon_256x256"), (512, "icon_256x256@2x"), (512, "icon_512x512"),
                     (1024, "icon_512x512@2x")] {
    guard let data = draw(size) else { continue }
    try data.write(to: URL(fileURLWithPath: "\(out)/\(name).png"))
}
