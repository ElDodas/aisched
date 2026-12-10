// aisched para macOS: panel en la barra de menús con el estado de cada cuenta y una ventana
// con la web local. No calcula nada: todo sale de `aisched serve` (127.0.0.1:8742).
// Ver ARCHITECTURE.md, ADR-005.
import AppKit
import SwiftUI
import WebKit

let baseURL = URL(string: "http://127.0.0.1:8742/")!
let planURL = URL(string: "http://127.0.0.1:8742/api/plan")!
let refreshEvery: TimeInterval = 60
let appName = "Planificador Cuotas IA"

// MARK: - Datos de /api/plan

struct PlanResponse: Decodable {
    let generatedAt: Date?
    let accounts: [AccountPlan]
}

struct AccountPlan: Decodable, Identifiable {
    struct Account: Decodable { let id: String; let provider: String; let plan: String? }
    let account: Account
    let source: String?
    let report: Report?
    let warnings: [String]?
    var id: String { account.id }
}

struct Report: Decodable {
    let week: Week?
    let today: Today?
    let advice: Advice?
    let credits: [Credit]?
    let mode: String?
    let modeReason: String?
}

struct Week: Decodable {
    let started: Bool
    let used: Double
    let remaining: Double
    let reachable: Double
    let lost: Double
    let resetsAt: Date?
}

struct Today: Decodable {
    let target: Double
    let done: Double?
}

struct Advice: Decodable {
    let severity: String
    let text: String
    let why: String?
}

struct Credit: Decodable, Identifiable {
    let id: String
    let title: String
    let status: String
    let value: Double?
    let valueAtCeiling: Double?
    let redeemAt: Date?
    let usefulExpiry: Date?
    let latestStart: Date?
}

// Las horas llegan en ISO-8601, con y sin fracción de segundo.
private let isoDecoder: JSONDecoder = {
    let d = JSONDecoder()
    d.keyDecodingStrategy = .convertFromSnakeCase
    let withFraction = ISO8601DateFormatter()
    withFraction.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    let plain = ISO8601DateFormatter()
    d.dateDecodingStrategy = .custom { decoder in
        let s = try decoder.singleValueContainer().decode(String.self)
        if let t = withFraction.date(from: s) ?? plain.date(from: s) { return t }
        throw DecodingError.dataCorruptedError(in: try decoder.singleValueContainer(),
                                               debugDescription: "fecha no válida: \(s)")
    }
    return d
}()

// MARK: - Formato

enum Fmt {
    static let locale = Locale(identifier: "es_ES")

    static func pts(_ v: Double) -> String {
        let f = NumberFormatter()
        f.locale = locale
        f.maximumFractionDigits = v < 10 && v != v.rounded() ? 1 : 0
        return f.string(from: v as NSNumber) ?? "\(Int(v))"
    }

    static func hour(_ t: Date) -> String {
        let f = DateFormatter(); f.locale = locale; f.dateFormat = "HH:mm"
        return f.string(from: t)
    }

    static func dayHour(_ t: Date) -> String {
        let f = DateFormatter(); f.locale = locale; f.dateFormat = "EEE d 'a las' HH:mm"
        return f.string(from: t)
    }

    static func day(_ t: Date) -> String {
        let f = DateFormatter(); f.locale = locale; f.dateFormat = "EEE d"
        return f.string(from: t)
    }

    // "en 4 h 5 min", "en 3 días"
    static func within(_ t: Date, from now: Date = Date()) -> String {
        let s = t.timeIntervalSince(now)
        if s <= 0 { return "ya" }
        let h = Int(s) / 3600, m = (Int(s) % 3600) / 60
        if h >= 48 { return "en \(h / 24) días" }
        if h >= 1 { return m > 0 ? "en \(h) h \(m) min" : "en \(h) h" }
        return "en \(max(1, m)) min"
    }
}

enum Severity {
    static let order = ["urgente": 0, "accion": 1, "espera": 2, "info": 3, "ok": 4]

    static func color(_ s: String?) -> Color {
        switch s {
        case "urgente": return Color(nsColor: .systemRed)
        case "accion": return Color(nsColor: .systemOrange)
        case "espera": return Color(nsColor: .systemBlue)
        default: return Color(nsColor: .systemGreen)
        }
    }

    static func symbol(_ s: String?) -> String {
        switch s {
        case "urgente": return "exclamationmark.circle.fill"
        case "accion": return "bolt.circle.fill"
        case "espera": return "clock.fill"
        default: return "checkmark.circle.fill"
        }
    }
}

// MARK: - Estado compartido

@MainActor
final class PlanModel: ObservableObject {
    @Published var accounts: [AccountPlan] = []
    @Published var generatedAt: Date?
    @Published var error: String?
    @Published var loading = false
    @Published var tick = Date()

    var topSeverity: String? {
        sorted.first?.report?.advice?.severity
    }

    // Orden de atención: gravedad del aviso y, a igualdad, lo que antes vence.
    var sorted: [AccountPlan] {
        accounts.sorted { a, b in
            let sa = Severity.order[a.report?.advice?.severity ?? ""] ?? 9
            let sb = Severity.order[b.report?.advice?.severity ?? ""] ?? 9
            if sa != sb { return sa < sb }
            return Self.deadline(a) < Self.deadline(b)
        }
    }

    private static func deadline(_ ap: AccountPlan) -> Date {
        var times: [Date] = []
        if let w = ap.report?.week, w.started, let r = w.resetsAt {
            if w.lost >= 1 { times.append(r) }
            times.append(r)
        }
        times.append(contentsOf: (ap.report?.credits ?? []).compactMap { $0.latestStart })
        return times.min() ?? .distantFuture
    }

    var onConnectionRefused: (() -> Void)?
    // onUpdate: al llegar datos nuevos, para que el icono no vaya un ciclo por detrás.
    var onUpdate: (() -> Void)?

    func refresh() {
        guard !loading else { return }
        loading = true
        var req = URLRequest(url: planURL)
        req.timeoutInterval = 100 // el servidor puede tardar si consulta las API
        req.cachePolicy = .reloadIgnoringLocalCacheData
        URLSession.shared.dataTask(with: req) { data, _, err in
            let decoded = data.flatMap { try? isoDecoder.decode(PlanResponse.self, from: $0) }
            let refused = (err as? URLError)?.code == .cannotConnectToHost
            let msg = err?.localizedDescription
            Task { @MainActor in
                self.loading = false
                if let decoded {
                    self.accounts = decoded.accounts
                    self.generatedAt = decoded.generatedAt
                    self.error = nil
                } else {
                    self.error = msg ?? "respuesta no válida de aisched"
                    if refused { self.onConnectionRefused?() }
                }
                self.tick = Date()
                self.onUpdate?()
            }
        }.resume()
    }
}

// MARK: - Panel

struct PanelView: View {
    @ObservedObject var model: PlanModel
    var openWindow: () -> Void
    var quit: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            if let err = model.error, model.accounts.isEmpty {
                errorBox(err)
            } else {
                ScrollView {
                    VStack(spacing: 10) {
                        ForEach(Array(model.sorted.enumerated()), id: \.element.id) { i, ap in
                            AccountCard(plan: ap, now: model.tick,
                                        lead: i == 0 && model.sorted.count > 1)
                        }
                    }
                    .padding(.horizontal, 12).padding(.vertical, 12)
                }
                .frame(maxHeight: maxListHeight)
            }
            Divider()
            footer
        }
        .frame(width: 400)
    }

    // Altura disponible bajo la barra de menús, menos cabecera y pie del panel.
    private var maxListHeight: CGFloat {
        max(260, (NSScreen.main?.visibleFrame.height ?? 800) - 150)
    }

    private var header: some View {
        HStack(spacing: 8) {
            Image(systemName: "gauge.with.dots.needle.67percent")
                .foregroundStyle(Severity.color(model.topSeverity))
            Text(appName).font(.system(size: 13, weight: .semibold))
            Spacer()
            if model.loading {
                ProgressView().controlSize(.small)
            } else if let t = model.generatedAt {
                Text("actualizado \(Fmt.hour(t))")
                    .font(.system(size: 11)).foregroundStyle(.secondary)
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 10)
    }

    private func errorBox(_ err: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Label("El planificador no responde", systemImage: "exclamationmark.circle.fill")
                .font(.system(size: 12, weight: .medium)).foregroundStyle(Color(nsColor: .systemRed))
            Text(err).font(.system(size: 11)).foregroundStyle(.secondary)
            Text("Reintentando. Si persiste: make install-agents")
                .font(.system(size: 11)).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(14)
    }

    private var footer: some View {
        HStack(spacing: 10) {
            Button(action: openWindow) {
                Label("Abrir planificador", systemImage: "calendar")
            }
            Button(action: { model.refresh() }) {
                Image(systemName: "arrow.clockwise")
            }
            .help("Actualizar")
            Spacer()
            Button(action: quit) { Text("Salir") }
                .help("Cerrar aisched")
        }
        .controlSize(.small)
        .padding(.horizontal, 14).padding(.vertical, 10)
    }
}

struct AccountCard: View {
    let plan: AccountPlan
    let now: Date
    // lead: la cuenta que hay que atender primero, resaltada.
    var lead: Bool = false

    private var week: Week? { plan.report?.week }
    private var advice: Advice? { plan.report?.advice }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            header
            if let a = advice { adviceBlock(a) }
            if let w = week, w.started { WeekBar(week: w) }
            footerLines
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(13)
        .background(Color(nsColor: .controlBackgroundColor).opacity(lead ? 0.8 : 0.5),
                    in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10)
            .strokeBorder(lead ? Severity.color(advice?.severity).opacity(0.75)
                               : Color.secondary.opacity(0.16),
                          lineWidth: lead ? 1.5 : 1))
    }

    private var header: some View {
        HStack(spacing: 6) {
            Circle().fill(Severity.color(advice?.severity)).frame(width: 7, height: 7)
            Text(title).font(.system(size: 13, weight: .semibold))
            if lead {
                Text("primero").font(.system(size: 10, weight: .semibold))
                    .padding(.horizontal, 5).padding(.vertical, 1)
                    .background(Severity.color(advice?.severity).opacity(0.2), in: Capsule())
                    .foregroundStyle(Severity.color(advice?.severity))
            }
            Spacer(minLength: 6)
            if let w = week, w.started, let r = w.resetsAt {
                Text("semana \(Fmt.within(r, from: now))")
                    .font(.system(size: 11)).foregroundStyle(.secondary)
                    .help("Se reinicia el \(Fmt.dayHour(r))")
            }
        }
    }

    private func adviceBlock(_ a: Advice) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(a.text)
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle(a.severity == "urgente" ? Severity.color(a.severity) : Color.primary)
                .fixedSize(horizontal: false, vertical: true)
            if let why = a.why {
                Text(why)
                    .font(.system(size: 11.5)).foregroundStyle(.secondary)
                    .lineSpacing(1.5)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private var footerLines: some View {
        VStack(alignment: .leading, spacing: 5) {
            if let t = plan.report?.today {
                line("target", "Hoy \(Fmt.pts(t.done ?? 0)) de \(Fmt.pts(t.target)) puntos")
            }
            if let c = nextCredit {
                line(c.status == "no_salvable" ? "xmark.circle" : "arrow.counterclockwise.circle",
                     creditLine(c))
            }
            if extraCredits > 0 {
                line("ellipsis.circle", extraCredits == 1 ? "Otro reinicio después" : "\(extraCredits) reinicios más después")
            }
            if let m = plan.report?.mode {
                line("speedometer", "Ritmo \(m)")
            }
            ForEach(Array(friendlyWarnings.enumerated()), id: \.offset) { _, w in
                line("info.circle", w, color: Color(nsColor: .systemOrange))
            }
        }
    }

    private func line(_ symbol: String, _ text: String, color: Color = .secondary) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Image(systemName: symbol).font(.system(size: 10)).foregroundStyle(color)
                .frame(width: 12)
            Text(text).font(.system(size: 11.5)).foregroundStyle(color)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
        }
    }

    private var title: String {
        let p = plan.account.provider == "codex" ? "Codex" : "Claude"
        let owner = plan.account.id.hasPrefix("personal-") ? "" : " · \(plan.account.id)"
        return p + (plan.account.plan.map { " \($0.capitalized)" } ?? "") + owner
    }

    // El panel no es un informe: solo el reinicio siguiente, y cuántos vienen detrás.
    private var sortedCredits: [Credit] {
        (plan.report?.credits ?? [])
            .sorted { ($0.usefulExpiry ?? .distantFuture) < ($1.usefulExpiry ?? .distantFuture) }
    }
    private var nextCredit: Credit? { sortedCredits.first }
    private var extraCredits: Int { max(0, sortedCredits.count - 1) }

    private func creditLine(_ c: Credit) -> String {
        if c.status == "no_salvable" { return "Reinicio sin salvar: ya no da tiempo" }
        guard let r = c.redeemAt, let e = c.usefulExpiry else { return c.title }
        let points = c.valueAtCeiling ?? c.value ?? 100
        let yieldText = points < 95 ? " · rinde el \(Fmt.pts(points)) %" : ""
        return "Canjear \(Fmt.day(r)) · sirve hasta \(Fmt.dayHour(e))\(yieldText)"
    }

    // Los avisos del colector vienen en inglés y con detalle técnico. En el panel se
    // traducen los conocidos, se quitan los repetidos (el respaldo repite el motivo del
    // fallo) y se ocultan los de contabilidad interna, que no piden nada al usuario.
    private var friendlyWarnings: [String] {
        var out: [String] = []
        for w in plan.warnings ?? [] {
            let l = w.lowercased()
            if l.contains("discarded") || l.contains("unknown limit kind") { continue }
            let text: String
            if l.contains("429") {
                text = "El proveedor limitó las consultas; se usa el último dato bueno."
            } else if l.contains("version unavailable") {
                text = "No se encuentra la CLI del proveedor; se usan datos locales."
            } else if l.contains("401") || l.contains("authentication") || l.contains("sign in with") {
                text = "Hay que volver a iniciar sesión en el proveedor."
            } else if l.contains("stale") || l.contains("obsolet") {
                text = "Dato antiguo: el proveedor no respondió en la última consulta."
            } else if l.hasPrefix("claude-hud fallback") {
                text = "Se usan los datos locales de claude-hud."
            } else {
                text = w
            }
            if !out.contains(text) { out.append(text) }
        }
        return out
    }
}

// WeekBar: gastado, alcanzable y lo que se va a perder.
struct WeekBar: View {
    let week: Week
    private let lostColor = Color(nsColor: .systemOrange).opacity(0.45)

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            GeometryReader { geo in
                let w = geo.size.width
                ZStack(alignment: .leading) {
                    Capsule().fill(Color.secondary.opacity(0.15))
                    HStack(spacing: 1.5) {
                        bar(.accentColor, width: w * week.used / 100)
                        bar(Color.accentColor.opacity(0.3), width: w * max(0, week.reachable) / 100)
                        bar(lostColor, width: w * max(0, week.lost) / 100)
                        Spacer(minLength: 0)
                    }
                }
            }
            .frame(height: 8)
            HStack(spacing: 10) {
                legend("gastado \(Fmt.pts(week.used)) %", .accentColor)
                legend("alcanzable \(Fmt.pts(week.reachable)) %", Color.accentColor.opacity(0.3))
                if week.lost >= 1 {
                    legend("se pierde \(Fmt.pts(week.lost)) %", lostColor)
                }
            }
            .padding(.top, 1)
        }
    }

    private func bar(_ c: Color, width: Double) -> some View {
        Capsule().fill(c).frame(width: max(0, width))
    }

    private func legend(_ text: String, _ c: Color) -> some View {
        HStack(spacing: 3) {
            Circle().fill(c).frame(width: 6, height: 6)
            Text(text).font(.system(size: 10)).foregroundStyle(.secondary)
        }
    }
}

// MARK: - Aplicación

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, WKNavigationDelegate {
    private let statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
    private let model = PlanModel()
    private let popover = NSPopover()
    private var window: NSWindow?
    private var webView: WKWebView?
    private var server: Process?
    private var timer: Timer?

    func applicationDidFinishLaunching(_ notification: Notification) {
        model.onConnectionRefused = { [weak self] in self?.startServerIfNeeded() }
        model.onUpdate = { [weak self] in self?.setIcon() }
        popover.behavior = .transient
        popover.contentViewController = NSHostingController(
            rootView: PanelView(model: model,
                                openWindow: { [weak self] in self?.openWindow() },
                                quit: { NSApp.terminate(nil) }))

        statusItem.button?.action = #selector(togglePanel)
        statusItem.button?.target = self
        statusItem.button?.sendAction(on: [.leftMouseUp, .rightMouseUp])
        setIcon()

        model.refresh()
        timer = Timer.scheduledTimer(withTimeInterval: refreshEvery, repeats: true) { _ in
            Task { @MainActor in
                self.model.refresh()
                self.setIcon()
            }
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        server?.terminate()
    }

    @objc private func togglePanel() {
        guard let button = statusItem.button else { return }
        if popover.isShown {
            popover.performClose(nil)
        } else {
            model.refresh()
            popover.show(relativeTo: button.bounds, of: button, preferredEdge: .minY)
            popover.contentViewController?.view.window?.makeKey()
        }
        setIcon()
    }

    private func setIcon() {
        let name: String
        switch model.topSeverity {
        case "urgente": name = "gauge.with.dots.needle.100percent"
        case "accion": name = "gauge.with.dots.needle.67percent"
        default: name = "gauge.with.dots.needle.33percent"
        }
        let img = NSImage(systemSymbolName: name, accessibilityDescription: appName)
        img?.isTemplate = true
        statusItem.button?.image = img
        statusItem.button?.toolTip = model.accounts.compactMap { a in
            a.report?.advice.map { "\(a.account.id): \($0.text)" }
        }.joined(separator: "\n")
    }

    // Si la web no responde: con el agente `serve` de launchd instalado se le pide que
    // arranque (lanzar otro servidor le quitaría el puerto y lo dejaría fallando en bucle);
    // sin agente, la app arranca el suyo con un PATH que incluya las CLI de los proveedores.
    private func startServerIfNeeded() {
        let fm = FileManager.default
        let home = fm.homeDirectoryForCurrentUser
        let agent = home.appendingPathComponent("Library/LaunchAgents/local.aisched.serve.plist")
        if fm.fileExists(atPath: agent.path) {
            let k = Process()
            k.executableURL = URL(fileURLWithPath: "/bin/launchctl")
            k.arguments = ["kickstart", "gui/\(getuid())/local.aisched.serve"]
            k.standardOutput = FileHandle.nullDevice
            k.standardError = FileHandle.nullDevice
            try? k.run()
            DispatchQueue.main.asyncAfter(deadline: .now() + 3) { self.model.refresh() }
            return
        }
        guard server == nil || server?.isRunning == false else { return }
        let bin = home.appendingPathComponent(".local/bin/aisched")
        guard fm.isExecutableFile(atPath: bin.path) else {
            model.error = "No se encuentra \(bin.path). Ejecuta `make install`."
            return
        }
        let p = Process()
        p.executableURL = bin
        p.arguments = ["serve"]
        var env = ProcessInfo.processInfo.environment
        let extra = ["\(home.path)/.local/bin", "/opt/homebrew/bin", "/usr/local/bin"]
        env["PATH"] = (extra + [env["PATH"] ?? "/usr/bin:/bin"]).joined(separator: ":")
        p.environment = env
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        do {
            try p.run()
            server = p
            DispatchQueue.main.asyncAfter(deadline: .now() + 2) { self.model.refresh() }
        } catch {
            model.error = "No se pudo arrancar el servidor: \(error.localizedDescription)"
        }
    }

    // MARK: ventana

    @objc private func openWindow() {
        popover.performClose(nil)
        if window == nil {
            let web = WKWebView(frame: .zero, configuration: WKWebViewConfiguration())
            web.navigationDelegate = self
            let w = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1180, height: 860),
                             styleMask: [.titled, .closable, .miniaturizable, .resizable],
                             backing: .buffered, defer: false)
            w.title = appName
            w.contentView = web
            w.isReleasedWhenClosed = false
            w.delegate = self
            w.setFrameAutosaveName("aisched.main")
            if w.frame.origin == .zero { w.center() }
            window = w
            webView = web
            web.load(URLRequest(url: baseURL))
        } else {
            // Al volver a abrir la ventana se recarga la página: si el servidor se actualizó,
            // la ventana seguía mostrando la versión vieja.
            webView?.reloadFromOrigin()
        }
        // Con la ventana abierta la app aparece en el Dock y en el conmutador de aplicaciones.
        NSApp.setActivationPolicy(.regular)
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }

    // Al cerrar la ventana vuelve a ser solo barra de menús.
    func windowWillClose(_ notification: Notification) {
        DispatchQueue.main.async { NSApp.setActivationPolicy(.accessory) }
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        // Una navegación cancelada (otra recarga en curso) no es un fallo del servidor.
        if (error as NSError).code == NSURLErrorCancelled { return }
        webView.loadHTMLString("""
        <body style="font:15px -apple-system;padding:40px;color:#444">
        <h2>El planificador no responde</h2><p>\(error.localizedDescription)</p>
        <p>Se reintenta en unos segundos. Si persiste: <code>make install-agents</code>.</p></body>
        """, baseURL: nil)
        startServerIfNeeded()
        DispatchQueue.main.asyncAfter(deadline: .now() + 5) { webView.load(URLRequest(url: baseURL)) }
    }

    // Los enlaces externos se abren en el navegador, no dentro de la app.
    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) {
        if let url = action.request.url, url.host != "127.0.0.1", url.scheme?.hasPrefix("http") == true {
            NSWorkspace.shared.open(url)
            decisionHandler(.cancel)
            return
        }
        decisionHandler(.allow)
    }
}

MainActor.assumeIsolated {
    let app = NSApplication.shared
    let delegate = AppDelegate()
    app.delegate = delegate
    app.setActivationPolicy(.accessory)
    app.run()
}
