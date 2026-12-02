// aisched para macOS: icono en la barra de menús con la instrucción de cada cuenta y una
// ventana propia con la web local. No calcula nada: todo sale de `aisched serve`
// (127.0.0.1:8742). Ver ARCHITECTURE.md, ADR-005.
import AppKit
import WebKit

let baseURL = URL(string: "http://127.0.0.1:8742/")!
let planURL = URL(string: "http://127.0.0.1:8742/api/plan")!
let refreshEvery: TimeInterval = 60

struct PlanResponse: Decodable {
    struct AccountPlan: Decodable {
        struct Account: Decodable { let id: String }
        struct Report: Decodable {
            struct Advice: Decodable { let severity: String; let text: String; let why: String? }
            let advice: Advice?
        }
        let account: Account
        let report: Report?
    }
    let accounts: [AccountPlan]
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate, NSMenuDelegate, WKNavigationDelegate {
    private let statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
    private var window: NSWindow?
    private var webView: WKWebView?
    private var plan: PlanResponse?
    private var lastError: String?
    private var server: Process?
    private var timer: Timer?

    func applicationDidFinishLaunching(_ notification: Notification) {
        let menu = NSMenu()
        menu.delegate = self
        statusItem.menu = menu
        setIcon(severity: nil)
        refresh()
        timer = Timer.scheduledTimer(withTimeInterval: refreshEvery, repeats: true) { _ in
            Task { @MainActor in self.refresh() }
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        server?.terminate()
    }

    // MARK: datos

    private func refresh() {
        var req = URLRequest(url: planURL)
        req.timeoutInterval = 100 // el servidor puede tardar si consulta las API
        URLSession.shared.dataTask(with: req) { data, _, err in
            let decoded = data.flatMap { try? JSONDecoder().decode(PlanResponse.self, from: $0) }
            let msg = err?.localizedDescription
            let refused = (err as? URLError)?.code == .cannotConnectToHost
            Task { @MainActor in
                if let decoded {
                    self.plan = decoded
                    self.lastError = nil
                } else {
                    self.lastError = msg ?? "respuesta no válida de aisched"
                    if refused { self.startServerIfNeeded() }
                }
                self.setIcon(severity: self.topSeverity())
                self.rebuildMenu()
            }
        }.resume()
    }

    // Si el agente de launchd no está activo, la app arranca su propio servidor.
    private func startServerIfNeeded() {
        guard server == nil || server?.isRunning == false else { return }
        let bin = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".local/bin/aisched")
        guard FileManager.default.isExecutableFile(atPath: bin.path) else {
            lastError = "No se encuentra \(bin.path). Ejecuta `make install`."
            return
        }
        let p = Process()
        p.executableURL = bin
        p.arguments = ["serve"]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        do {
            try p.run()
            server = p
            DispatchQueue.main.asyncAfter(deadline: .now() + 2) { self.refresh() }
        } catch {
            lastError = "No se pudo arrancar aisched serve: \(error.localizedDescription)"
        }
    }

    private static let rank = ["urgente": 0, "accion": 1, "espera": 2, "info": 3, "ok": 4]

    private func topSeverity() -> String? {
        plan?.accounts.compactMap { $0.report?.advice?.severity }
            .min { (Self.rank[$0] ?? 9) < (Self.rank[$1] ?? 9) }
    }

    private func setIcon(severity: String?) {
        let name: String
        switch severity {
        case "urgente": name = "exclamationmark.circle.fill"
        case "accion": name = "gauge.with.dots.needle.67percent"
        default: name = "gauge.with.dots.needle.33percent"
        }
        let img = NSImage(systemSymbolName: name, accessibilityDescription: "aisched")
        img?.isTemplate = true
        statusItem.button?.image = img
        statusItem.button?.toolTip = plan?.accounts.compactMap { a in
            a.report?.advice.map { "\(a.account.id): \($0.text)" }
        }.joined(separator: "\n") ?? "aisched"
    }

    // MARK: menú

    func menuWillOpen(_ menu: NSMenu) { rebuildMenu() }

    private func rebuildMenu() {
        guard let menu = statusItem.menu else { return }
        menu.removeAllItems()
        if let err = lastError {
            menu.addItem(disabled("Sin datos: \(err)"))
            menu.addItem(.separator())
        }
        for a in plan?.accounts ?? [] {
            menu.addItem(disabled(a.account.id, bold: true))
            if let adv = a.report?.advice {
                let mark = adv.severity == "urgente" ? "⚠︎ " : ""
                let item = disabled(mark + adv.text)
                item.toolTip = adv.why
                menu.addItem(item)
            } else {
                menu.addItem(disabled("sin plan"))
            }
            menu.addItem(.separator())
        }
        menu.addItem(withTitle: "Abrir planificador", action: #selector(openWindow), keyEquivalent: "o").target = self
        menu.addItem(withTitle: "Actualizar", action: #selector(reloadAll), keyEquivalent: "r").target = self
        menu.addItem(.separator())
        menu.addItem(withTitle: "Salir de aisched", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
    }

    private func disabled(_ title: String, bold: Bool = false) -> NSMenuItem {
        let item = NSMenuItem(title: title, action: nil, keyEquivalent: "")
        if bold {
            item.attributedTitle = NSAttributedString(string: title,
                attributes: [.font: NSFont.boldSystemFont(ofSize: NSFont.systemFontSize)])
        }
        item.isEnabled = false
        return item
    }

    @objc private func reloadAll() {
        refresh()
        webView?.reload()
    }

    // MARK: ventana

    @objc private func openWindow() {
        if window == nil {
            let web = WKWebView(frame: .zero, configuration: WKWebViewConfiguration())
            web.navigationDelegate = self
            let w = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1180, height: 860),
                             styleMask: [.titled, .closable, .miniaturizable, .resizable],
                             backing: .buffered, defer: false)
            w.title = "aisched"
            w.contentView = web
            w.isReleasedWhenClosed = false
            w.setFrameAutosaveName("aisched.main")
            if w.frame.origin == .zero { w.center() }
            window = w
            webView = web
            web.load(URLRequest(url: baseURL))
        }
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        webView.loadHTMLString("""
        <body style="font:15px -apple-system;padding:40px;color:#444">
        <h2>aisched no responde</h2><p>\(error.localizedDescription)</p>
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
