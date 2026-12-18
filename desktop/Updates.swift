import Cocoa
import CryptoKit
import Security
import Darwin

let cageUpdateBundleID = "io.github.lee-xeo.claude-cage"

enum CageProfile {
    static var clientOnly: Bool { Bundle.main.object(forInfoDictionaryKey: "CageClientOnly") as? Bool == true }
    static var macGuestTrial: Bool { Bundle.main.bundleIdentifier == cageUpdateBundleID + ".macos-trial" }
    static var intelMacTest: Bool { Bundle.main.bundleIdentifier == cageUpdateBundleID + ".intel-macos-test" }
    static func configURL() -> URL {
        if macGuestTrial {
            return FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".claude-cage/macos-trial/config.json")
        }
        if let path = ProcessInfo.processInfo.environment["CLAUDE_CAGE_CONFIG"], !path.isEmpty {
            return URL(fileURLWithPath: path).standardizedFileURL
        }
        if intelMacTest {
            return FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".claude-cage-intel-test/config.json")
        }
        return FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(clientOnly ? ".claude-cage/client/config.json" : ".claude-cage/config.json")
    }

    // Every helper and relaunched app inherits the same absolute profile, even
    // when its working directory differs from the original launch directory.
    static func pinEnvironment() { setenv("CLAUDE_CAGE_CONFIG", configURL().path, 1) }
}

final class CageUpdateValidation {
    private let lock = NSLock()
    private let completion = DispatchGroup()
    private var cancelled = false
    private var process: Process?

    init() { completion.enter() }
    func checkCancellation() throws {
        lock.lock(); defer { lock.unlock() }
        if cancelled { throw CageUpdateError("更新验证已取消") }
    }
    func start(_ value: Process) throws {
        lock.lock(); defer { lock.unlock() }
        if cancelled { throw CageUpdateError("更新验证已取消") }
        try value.run()
        process = value
    }
    func released(_ value: Process) {
        lock.lock(); defer { lock.unlock() }
        if process === value { process = nil }
    }
    func cancel() {
        lock.lock(); cancelled = true; let active = process; lock.unlock()
        if let active { CageUpdateFiles.stop(active) }
    }
    func finish() { completion.leave() }
    func wait() { completion.wait() }
}

struct CageUpdateError: LocalizedError {
    let message: String
    var errorDescription: String? { message }
    init(_ message: String) { self.message = message }
}

struct CageUpdatePlan: Codable {
    let version: String
    let team: String
    let target: String
    let candidate: String
    let backup: String
    let parentPID: Int32
    let resultPath: String
    // An unattended update relaunches the new version without taking focus.
    var activates: Bool? = nil
}

/// The workbench's answer to "may I install now?" (cage prepare-update
/// --app-update) and the files silent mode shares with it. Pure functions,
/// so the decision path is tested without a workbench.
enum CageUpdateDecision {
    struct Blocker: Equatable {
        let id: String, label: String, interruptible: Bool, unknown: Bool
        var value: [String: Any] { ["id": id, "label": label, "interruptible": interruptible, "unknown": unknown] }
    }
    enum Outcome: Equatable {
        case prepared(attempt: String)
        case blocked(code: String, message: String, blockers: [Blocker])
        /// The workbench stopped the environment for attempt, but the
        /// handoff did not complete: nothing is installed, and the record is
        /// closed so that the next workbench brings the environment back.
        case abandoned(attempt: String, message: String)
        case failed(String)
    }
    static let attemptPattern = #"^[0-9a-f]{16}\z"#
    private static let idPattern = #"^[A-Za-z0-9:._-]{1,128}\z"#
    private static let releasePattern = #"^[0-9a-f]{32}\z"#
    /// How long a silent request may wait for the shell; the workbench uses
    /// the same hour.
    static let requestLifetime: TimeInterval = 3600
    /// Set by the installer for a relaunch that must stay behind the
    /// person's windows (an unattended update and its recovery).
    static let backgroundKey = "CAGE_UPDATE_BACKGROUND"

    static func arguments(version: String, silentRequest: String?, confirmed: [String]) -> [String] {
        var arguments = ["prepare-update", "--stop", "--json", "--app-update", version, "--trigger", silentRequest == nil ? "click" : "silent"]
        let ids = confirmed.filter { $0.range(of: idPattern, options: .regularExpression) != nil && !$0.contains(",") }
        if !ids.isEmpty { arguments += ["--confirmed", ids.joined(separator: ",")] }
        if let silentRequest { arguments += ["--request", silentRequest] }
        return arguments
    }
    /// prepare-update prints one JSON line per event: "stopped" with the
    /// attempt as soon as the workbench has stopped the environment, then
    /// the outcome. A known attempt without a "prepared" outcome (an error
    /// later, or the command killed) is an abandoned installation.
    static func outcome(_ data: Data, exitStatus: Int32) -> Outcome {
        guard data.count <= 262144, let text = String(data: data, encoding: .utf8) else { return .failed("无法确认环境已停止") }
        var attempt = ""
        var last: [String: Any]?
        for line in text.split(separator: "\n") {
            guard let value = try? JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any] else { continue }
            if ["stopped", "prepared", "abandoned"].contains(value["status"] as? String ?? ""), let id = value["attempt"] as? String,
               id.range(of: attemptPattern, options: .regularExpression) != nil { attempt = id }
            last = value
        }
        guard let value = last else { return attempt.isEmpty ? .failed("无法确认环境已停止") : .abandoned(attempt: attempt, message: "环境已停止，但升级没有继续") }
        let message = value["message"] as? String ?? ""
        switch value["status"] as? String {
        case "prepared" where exitStatus == 0:
            return .prepared(attempt: attempt)
        case _ where !attempt.isEmpty:
            return .abandoned(attempt: attempt, message: message.isEmpty ? "环境已停止，但升级没有继续" : message)
        case "blocked" where exitStatus == 0:
            // What the workbench names is shown again in the confirmation.
            let blockers = (value["blockers"] as? [[String: Any]] ?? []).prefix(32).compactMap { item -> Blocker? in
                guard let id = item["id"] as? String, id.range(of: idPattern, options: .regularExpression) != nil,
                      let label = item["label"] as? String, !label.isEmpty, label.count <= 200 else { return nil }
                return Blocker(id: id, label: label, interruptible: item["interruptible"] as? Bool == true, unknown: item["unknown"] as? Bool == true)
            }
            return .blocked(code: value["code"] as? String ?? "busy", message: message.isEmpty ? "当前不能升级，请稍后再试" : message, blockers: blockers)
        default:
            return .failed(message.isEmpty ? "环境未能安全停止，更新未安装" : message)
        }
    }
    /// The installer's go-ahead carries the attempt so that its result can be
    /// matched to the workbench's record: "COMMIT\n" or "COMMIT <attempt>\n".
    static func commitLine(attempt: String) -> Data {
        Data((attempt.isEmpty ? "COMMIT\n" : "COMMIT \(attempt)\n").utf8)
    }
    static func commitAttempt(_ command: Data) -> String? {
        guard let text = String(data: command, encoding: .utf8), text.hasSuffix("\n") else { return nil }
        let line = text.dropLast()
        if line == "COMMIT" { return "" }
        guard line.hasPrefix("COMMIT ") else { return nil }
        let attempt = String(line.dropFirst("COMMIT ".count))
        return attempt.range(of: attemptPattern, options: .regularExpression) == nil ? nil : attempt
    }
    /// updates/policy.json says silent; anything else (missing, invalid) is manual.
    static func silentMode(_ data: Data?) -> Bool {
        guard let data, data.count <= 262144, let value = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return false }
        return value["mode"] as? String == "silent"
    }
    /// updates/silent-request.json, written by the workbench's idle tick. A
    /// request older than its lifetime (or from the future) is ignored: the
    /// workbench that made it has moved on.
    static func silentRequest(_ data: Data?, current: String, now: Date = Date()) -> (id: String, version: String, release: String)? {
        guard let data, data.count <= 4096, let value = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let id = value["id"] as? String, id.range(of: attemptPattern, options: .regularExpression) != nil,
              let version = value["version"] as? String, CageUpdateVersion.isNewer(version, than: current),
              !version.contains("-") || current.contains("-"),
              let release = value["release"] as? String, release.range(of: releasePattern, options: .regularExpression) != nil,
              let decided = (value["decided_at"] as? String).flatMap(date),
              now.timeIntervalSince(decided) < requestLifetime, decided.timeIntervalSince(now) < 300 else { return nil }
        return (id, version, release)
    }
    private static func date(_ text: String) -> Date? {
        let formatter = ISO8601DateFormatter()
        if let value = formatter.date(from: text) { return value }
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.date(from: text)
    }
    /// updates/silent-outcome.json: how an unattended request ended before
    /// it reached the workbench's decision. stage is download, verify or
    /// prepare; code is the download's own class when it has one.
    static func silentOutcome(request: String, version: String, release: String, stage: String, code: String, message: String) -> Data {
        let value: [String: String] = ["request": request, "version": version, "release": release, "stage": stage, "code": code, "message": String(message.prefix(200))]
        return (try? JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])) ?? Data()
    }
    /// A relaunch by the installer for an unattended update (or its
    /// recovery) stays behind the person's windows. Read once at launch.
    static func launchesInBackground(_ environment: [String: String]) -> Bool {
        environment[backgroundKey] == "1"
    }
    /// A click during an unattended download or verification takes it over:
    /// the same files, installed as the person's click (in front, with the
    /// confirmation). Once the installer runs, the click waits.
    static func clickTakesOver(phase: String, installerStarted: Bool) -> Bool {
        !installerStarted && ["checking", "downloading", "downloaded", "verifying"].contains(phase)
    }
    /// A silent request for one version never installs a package verified
    /// for another: that package is removed and the requested one fetched.
    static func dropsPrepared(version held: String, for requested: String) -> Bool {
        held != requested
    }
    /// "cage app-update silent-available" answers with one JSON line,
    /// {"available":…,"reason":…}: the workbench's own rule and real-machine
    /// gate. Only a clear yes counts; an older cage, an error or noise is no.
    static func silentAvailable(_ output: Data?) -> Bool {
        guard let output, output.count < 4096 else { return false }
        for line in String(decoding: output, as: UTF8.self).split(separator: "\n").reversed() {
            if let value = try? JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any] { return value["available"] as? Bool == true }
        }
        return false
    }
    /// A notice for a failed update nobody watched. osascript reads the title
    /// and the text from its arguments, never from the script.
    static func notificationArguments(title: String, message: String) -> [String] {
        ["-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", title, String(message.prefix(300))]
    }
}

/// A deadline on the uptime clock, which stops while the Mac sleeps: a wait
/// that spans a sleep is not cut short by it, unlike one on Date().
struct CageUptimeDeadline {
    private let end: TimeInterval
    private let clock: () -> TimeInterval
    init(after seconds: TimeInterval, clock: @escaping () -> TimeInterval = { ProcessInfo.processInfo.systemUptime }) {
        self.clock = clock
        end = clock() + seconds
    }
    var expired: Bool { clock() >= end }
}

enum CageUpdateVersion {
    static func isNewer(_ candidate: String, than current: String) -> Bool {
        func parts(_ text: String) -> ([Int], [String])? {
            guard text.range(of: "^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\\.[0-9A-Za-z-]+)*)?\\z", options: .regularExpression) != nil else { return nil }
            let sections = text.split(separator: "-", maxSplits: 1).map(String.init)
            let numbers = sections[0].split(separator: ".").compactMap { Int($0) }
            guard numbers.count == 3 else { return nil }
            let pre = sections.count == 2 ? sections[1].split(separator: ".").map(String.init) : []
            if pre.contains(where: { $0.count > 1 && $0.first == "0" && $0.allSatisfy(\.isNumber) }) { return nil }
            return (numbers, pre)
        }
        guard let (a, ap) = parts(candidate), let (b, bp) = parts(current) else { return false }
        for i in 0..<3 where a[i] != b[i] { return a[i] > b[i] }
        if ap.isEmpty || bp.isEmpty { return ap.isEmpty && !bp.isEmpty }
        for i in 0..<min(ap.count, bp.count) where ap[i] != bp[i] {
            let x = ap[i], y = bp[i], xn = x.allSatisfy(\.isNumber), yn = y.allSatisfy(\.isNumber)
            if xn && yn { return x.count == y.count ? x > y : x.count > y.count }
            if xn != yn { return !xn }
            return x > y
        }
        return ap.count > bp.count
    }
}

enum CageUpdateFiles {
    static func restore(backup: URL, target: URL, manager: FileManager) throws {
        let copy = backup.deletingLastPathComponent().appendingPathComponent("restore-" + UUID().uuidString + ".app")
        try FileManager.default.copyItem(at: backup, to: copy)
        defer { try? FileManager.default.removeItem(at: copy) }
        if FileManager.default.fileExists(atPath: target.path) {
            _ = try manager.replaceItemAt(target, withItemAt: copy, backupItemName: nil, options: [.usingNewMetadataOnly])
        } else {
            try manager.moveItem(at: copy, to: target)
        }
    }
    static func replaceAndVerify(target: URL, candidate: URL, backup: URL, manager: FileManager, onReplace: () -> Void = {}, restoreOriginal: (() throws -> Void)? = nil, verify: (URL) throws -> Void) throws {
        do {
            _ = try manager.replaceItemAt(target, withItemAt: candidate, backupItemName: nil, options: [.usingNewMetadataOnly])
            onReplace()
            try verify(target)
        } catch {
            do {
                if let restoreOriginal { try restoreOriginal() }
                else { try restore(backup: backup, target: target, manager: manager) }
            }
            catch { throw CageUpdateError("安装与自动恢复均未完成，原应用备份已保留") }
            throw CageUpdateError("安装验证失败，已恢复原应用")
        }
    }
    static func privateDirectory(_ url: URL) throws {
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let values = try url.resourceValues(forKeys: [.isSymbolicLinkKey, .isDirectoryKey])
        guard values.isDirectory == true, values.isSymbolicLink != true else { throw CageUpdateError("更新目录无效") }
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: url.path)
    }
    static func write(_ data: Data, to url: URL) throws {
        try data.write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }
    /// The installer's result goes to updates/last-result.json or, when that
    /// cannot be written, once more to app-update-result.json beside the
    /// updates folder. The app and the workbench read the newer of the two.
    /// Returns where it was written; nil when nowhere (logged).
    static func writeResult(_ data: Data, primary: URL, write: (Data, URL) throws -> Void = CageUpdateFiles.write) -> URL? {
        for url in [primary, resultFallback(for: primary)] {
            do { try write(data, url); return url }
            catch { NSLog("Super Cage update result not written to %@: %@", url.path, error.localizedDescription) }
        }
        return nil
    }
    static func resultFallback(for primary: URL) -> URL {
        primary.deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("app-update-result.json")
    }
    /// The newer of the two result files, as the workbench reads them.
    static func readResult(primary: URL) -> Data? {
        var newest: (date: Date, data: Data)?
        for url in [primary, resultFallback(for: primary)] {
            // attributesOfItem, not URL resource values: those are cached.
            guard let attributes = try? FileManager.default.attributesOfItem(atPath: url.path),
                  attributes[.type] as? FileAttributeType == .typeRegular, (attributes[.size] as? Int ?? 0) < 16384,
                  let date = attributes[.modificationDate] as? Date, let data = try? Data(contentsOf: url) else { continue }
            if newest == nil || date > newest!.date { newest = (date, data) }
        }
        return newest?.data
    }
    static func digest(_ url: URL, validation: CageUpdateValidation? = nil) throws -> String {
        let file = try FileHandle(forReadingFrom: url)
        defer { try? file.close() }
        var hash = SHA256()
        while let data = try file.read(upToCount: 1024 * 1024), !data.isEmpty { try validation?.checkCancellation(); hash.update(data: data) }
        return hash.finalize().map { String(format: "%02x", $0) }.joined()
    }
    static func stop(_ process: Process) {
        guard process.isRunning else { return }
        process.terminate()
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 2) {
            if process.isRunning { Darwin.kill(process.processIdentifier, SIGKILL) }
        }
    }
    static func run(_ executable: String, _ arguments: [String], timeout: TimeInterval = 90, validation: CageUpdateValidation? = nil) throws -> Data {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: executable)
        process.arguments = arguments
        let pipe = Pipe(); process.standardOutput = pipe; process.standardError = pipe
        let expiration = DispatchWorkItem { stop(process) }
        if let validation { try validation.start(process) } else { try process.run() }
        defer { validation?.released(process) }
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + timeout, execute: expiration)
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit(); expiration.cancel()
        try validation?.checkCancellation()
        guard process.terminationStatus == 0, data.count <= 1024 * 1024 else { throw CageUpdateError("本机更新验证未完成，请重试") }
        return data
    }
    static func signingInfo(_ url: URL, bundle: Bool, expectedTeam: String? = nil) throws -> String {
        var code: SecStaticCode?
        guard SecStaticCodeCreateWithPath(url as CFURL, [], &code) == errSecSuccess, let code else { throw CageUpdateError("无法读取应用签名") }
        var requirement: SecRequirement?
        let identity = bundle ? " and identifier \"\(cageUpdateBundleID)\"" : ""
        let team = expectedTeam.map { " and certificate leaf[subject.OU] = \"\($0)\"" } ?? ""
        let expression = "anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists\(identity)\(team)"
        guard SecRequirementCreateWithString(expression as CFString, [], &requirement) == errSecSuccess else { throw CageUpdateError("无法建立发布者签名要求") }
        let flags = SecCSFlags(rawValue: kSecCSStrictValidate | kSecCSCheckAllArchitectures | kSecCSCheckNestedCode)
        guard SecStaticCodeCheckValidity(code, flags, requirement) == errSecSuccess else { throw CageUpdateError("更新应用的 Apple 签名无效或发布者不匹配") }
        var information: CFDictionary?
        guard SecCodeCopySigningInformation(code, SecCSFlags(rawValue: kSecCSSigningInformation), &information) == errSecSuccess,
              let info = information as? [String: Any], let actual = info[kSecCodeInfoTeamIdentifier as String] as? String,
              actual.range(of: "^[A-Z0-9]{10}$", options: .regularExpression) != nil else { throw CageUpdateError("当前开发构建没有可验证的发布者，无法自动安装更新") }
        if let expectedTeam, actual != expectedTeam { throw CageUpdateError("更新应用的发布者不匹配") }
        return actual
    }
    static func verifyArchitecture(_ executable: URL, validation: CageUpdateValidation? = nil) throws {
        #if arch(x86_64)
        let architecture = "x86_64"
        #else
        let architecture = "arm64"
        #endif
        _ = try run("/usr/bin/lipo", [executable.path, "-verify_arch", architecture], validation: validation)
    }
    static func verifyApp(_ url: URL, version: String, team: String, gatekeeper: Bool = true, validation: CageUpdateValidation? = nil) throws {
        try validation?.checkCancellation()
        let values = try url.resourceValues(forKeys: [.isDirectoryKey, .isSymbolicLinkKey])
        guard values.isDirectory == true, values.isSymbolicLink != true, url.pathExtension == "app" else { throw CageUpdateError("更新包中缺少有效的 Super Cage.app") }
        let plist = url.appendingPathComponent("Contents/Info.plist")
        guard let info = try PropertyListSerialization.propertyList(from: Data(contentsOf: plist), format: nil) as? [String: Any],
              info["CFBundleIdentifier"] as? String == cageUpdateBundleID,
              info["CageVersion"] as? String == version,
              info["CFBundleExecutable"] as? String == "Cage" else { throw CageUpdateError("更新包的应用身份或版本不匹配") }
        if let minimum = info["LSMinimumSystemVersion"] as? String {
            let parts = minimum.split(separator: ".").compactMap { Int($0) }
            guard minimum.range(of: "^[0-9]+(\\.[0-9]+){0,2}$", options: .regularExpression) != nil,
                  (1...3).contains(parts.count), ProcessInfo.processInfo.isOperatingSystemAtLeast(OperatingSystemVersion(majorVersion: parts[0], minorVersion: parts.count > 1 ? parts[1] : 0, patchVersion: parts.count > 2 ? parts[2] : 0)) else { throw CageUpdateError("此更新需要更高版本的 macOS") }
        }
        _ = try signingInfo(url, bundle: true, expectedTeam: team)
        try verifyArchitecture(url.appendingPathComponent("Contents/MacOS/Cage"), validation: validation)
        for name in ["cage", "mihomo", "CageUpdateInstaller"] {
            let nested = url.appendingPathComponent("Contents/Resources/\(name)")
            guard FileManager.default.fileExists(atPath: nested.path) else { throw CageUpdateError("更新包缺少必要的应用组件") }
            _ = try signingInfo(nested, bundle: false, expectedTeam: team)
        }
        if gatekeeper { _ = try run("/usr/sbin/spctl", ["--assess", "--type", "execute", "--verbose=2", url.path], validation: validation) }
        try validation?.checkCancellation()
    }
    static func validateTree(_ app: URL, validation: CageUpdateValidation? = nil) throws {
        let base = app.resolvingSymlinksInPath().path + "/"
        guard let items = FileManager.default.enumerator(at: app, includingPropertiesForKeys: [.isRegularFileKey, .fileSizeKey, .isSymbolicLinkKey], options: []) else { throw CageUpdateError("无法检查更新包内容") }
        var total: Int64 = 0
        var count = 0
        for case let entry as URL in items {
            try validation?.checkCancellation()
            count += 1
            guard count <= 50000, entry.resolvingSymlinksInPath().path.hasPrefix(base) else { throw CageUpdateError("更新包包含越界文件或过多文件") }
            let values = try entry.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
            if values.isRegularFile == true { total += Int64(values.fileSize ?? 0) }
            guard total <= 1024 * 1024 * 1024 else { throw CageUpdateError("解包后的应用超过 1 GiB") }
        }
    }
    static func withMountedImage<T>(archive: URL, directory: URL, validation: CageUpdateValidation? = nil, body: (URL) throws -> T) throws -> T {
        let mount = directory.appendingPathComponent("mount", isDirectory: true)
        try privateDirectory(mount)
        defer {
            if (try? run("/usr/bin/hdiutil", ["detach", mount.path], timeout: 30)) == nil {
                _ = try? run("/usr/bin/hdiutil", ["detach", "-force", mount.path], timeout: 30)
            }
        }
        _ = try run("/usr/bin/hdiutil", ["attach", "-readonly", "-nobrowse", "-noautoopen", "-mountpoint", mount.path, archive.path], validation: validation)
        try validation?.checkCancellation()
        return try body(mount)
    }
    // Images published before the Super Cage rename hold Cage.app. The private
    // verified copy keeps its fixed name, which the installer helper checks.
    static func imageApp(in mount: URL) throws -> URL {
        for name in ["Super Cage.app", "Cage.app"] {
            let url = mount.appendingPathComponent(name, isDirectory: true)
            if FileManager.default.fileExists(atPath: url.path) { return url }
        }
        throw CageUpdateError("更新包中缺少有效的 Super Cage.app")
    }
    static func extract(archive: URL, hash: String, version: String, team: String, directory: URL, validation: CageUpdateValidation? = nil) throws -> URL {
        guard try digest(archive, validation: validation) == hash else { throw CageUpdateError("安装包下载后发生变化，请重新下载") }
        return try withMountedImage(archive: archive, directory: directory, validation: validation) { mount in
            let source = try imageApp(in: mount)
            try validateTree(source, validation: validation)
            try verifyApp(source, version: version, team: team, validation: validation)
            let target = directory.appendingPathComponent("Cage.app", isDirectory: true)
            _ = try run("/usr/bin/ditto", [source.path, target.path], validation: validation)
            try validateTree(target, validation: validation)
            try verifyApp(target, version: version, team: team, validation: validation)
            return target
        }
    }
}

/// Owns update state for one native window. All state transitions run on main.
final class CageAppUpdater {
    private let bundleURL: URL
    private let root: URL
    private let onChange: ([String: Any]) -> Void
    private let quit: () -> Void
    private let reconnect: () -> Void
    private var state: [String: Any]
    private var worker: Process?
    private var validationTask: CageUpdateValidation?
    private var installer: Process?
    private var installerInput: Pipe?
    private var prepared: (directory: URL, app: URL, version: String, team: String)?
    private var generation = 0
    private var launchAcknowledged = false
    private var workbenchInitialized = false
    private var waitingForTermination = false
    private var installationCommitted = false
    // What the current install was asked for: the interruptions the person
    // confirmed, or the workbench's unattended request.
    private var confirmed: [String] = []
    private var silentRequest: String?
    // The unattended request's version and release, and how far it got
    // (download, verify, prepare) before the workbench's decision.
    private var silentVersion = ""
    private var silentRelease = ""
    private var silentStage: String?
    // A page that predates the confirmation sends no confirmed list; its
    // click keeps the earlier stop-and-handoff path.
    private var askWorkbench = false
    private var silentActivity: NSObjectProtocol?
    private var silentWatch: DispatchSourceFileSystemObject?
    // The request the workbench's gate said yes to, and whether it is asked.
    private var silentGateAnswer: String?
    private var silentGateAsking = false

    init(bundleURL: URL, onChange: @escaping ([String: Any]) -> Void, quit: @escaping () -> Void, reconnect: @escaping () -> Void) {
        self.bundleURL = bundleURL.resolvingSymlinksInPath()
        self.onChange = onChange; self.quit = quit; self.reconnect = reconnect
        root = CageProfile.configURL().deletingLastPathComponent().appendingPathComponent("updates", isDirectory: true)
        let version = Bundle(url: bundleURL)?.object(forInfoDictionaryKey: "CageVersion") as? String ?? "开发版本"
        state = ["phase": "idle", "currentVersion": version, "message": ""]
        if let data = CageUpdateFiles.readResult(primary: root.appendingPathComponent("last-result.json")),
           let result = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
            state["message"] = result["message"] as? String ?? ""
            if result["success"] as? Bool == false { state["phase"] = "failed"; state["retryable"] = true }
        }
    }
    /// confirmed lists the interruption ids the person accepted in the
    /// confirmation. A page can never ask for an unattended install.
    func handle(_ operation: String, confirmed: [String]? = nil) -> [String: Any] {
        if operation == "install" && silentRequest != nil && CageUpdateDecision.clickTakesOver(phase: state["phase"] as? String ?? "", installerStarted: installer != nil) {
            // The person's click takes over the unattended download: the
            // same files, then the confirmation and a relaunch in front.
            self.confirmed = confirmed ?? []; askWorkbench = confirmed != nil
            silentRequest = nil; silentStage = nil
            endSilentActivity()
            return state
        }
        if operation == "install" && !busyInstalling { self.confirmed = confirmed ?? []; askWorkbench = confirmed != nil; silentRequest = nil; silentStage = nil }
        return dispatch(operation)
    }
    private var busyInstalling: Bool {
        ["checking", "downloading", "downloaded", "verifying", "installing"].contains(state["phase"] as? String ?? "") || worker != nil || validationTask != nil || installer != nil
    }
    private func dispatch(_ operation: String) -> [String: Any] {
        if Bundle(url: bundleURL)?.bundleIdentifier == cageUpdateBundleID + ".intel-macos-test" {
            if state["phase"] as? String != "manual" {
                change(["phase": "manual", "message": "Intel 测试版通过独立测试包更新。"])
            }
            return state
        }
        if Bundle(url: bundleURL)?.bundleIdentifier == cageUpdateBundleID + ".macos-trial" {
            if state["phase"] as? String != "manual" {
                change(["phase": "manual", "message": "macOS 客机试用版通过本机安装更新。"])
            }
            return state
        }
        if Bundle(url: bundleURL)?.object(forInfoDictionaryKey: "CageClientOnly") as? Bool == true {
            if state["phase"] as? String != "manual" || operation != "status" {
                change(["phase": "manual", "message": "轻量客户端使用独立安装包更新；连接配置会保留，云端任务不受影响。"])
            }
            return state
        }
        #if arch(x86_64)
        // The current public desktop update channel supplies ARM64 packages.
        if Bundle(url: bundleURL)?.bundleIdentifier == cageUpdateBundleID {
            if state["phase"] as? String != "manual" {
                change(["phase": "manual", "message": "Intel 开发构建通过独立安装包更新。"])
            }
            return state
        }
        #endif
        let busy = ["checking", "downloading", "downloaded", "verifying", "installing"].contains(state["phase"] as? String ?? "")
        if ["check", "install"].contains(operation), let value = state["retryAt"] as? String,
           let date = ISO8601DateFormatter().date(from: value), date > Date() { return state }
        switch operation {
        case "status": break
        case "check": if !busy && worker == nil && validationTask == nil && installer == nil && prepared == nil { startDownload(checkOnly: true) }
        case "install":
            if !busy && worker == nil && validationTask == nil && installer == nil { if prepared != nil { beginInstallation() } else { startDownload(checkOnly: false) } }
        case "cancel":
            if installer == nil && state["phase"] as? String != "installing" { generation += 1; if let worker { CageUpdateFiles.stop(worker) }; validationTask?.cancel(); change(["phase": prepared == nil ? "available" : "ready", "message": "更新已暂停，可稍后继续", "retryable": true]) }
        default: break
        }
        return state
    }
    func cancelForTermination() {
        generation += 1
        if let worker { CageUpdateFiles.stop(worker) }
        validationTask?.cancel()
        try? installerInput?.fileHandleForWriting.close()
        if !installationCommitted, let installer { CageUpdateFiles.stop(installer) }
    }
    func prepareForTermination(_ completion: @escaping () -> Void) -> Bool {
        if installationCommitted { return false }
        if waitingForTermination { return true }
        let download = worker, validation = validationTask, helper = installer
        let directory = prepared?.directory
        cancelForTermination()
        guard download != nil || validation != nil || helper != nil || directory != nil else { return false }
        waitingForTermination = true
        change(["message": "正在取消更新并清理临时文件…"])
        DispatchQueue.global(qos: .utility).async {
            download?.waitUntilExit()
            validation?.wait()
            helper?.waitUntilExit()
            if let directory { try? FileManager.default.removeItem(at: directory) }
            DispatchQueue.main.async { self.waitingForTermination = false; completion() }
        }
        return true
    }
    var awaitingInitialWorkbench: Bool {
        guard let token = ProcessInfo.processInfo.environment["CAGE_UPDATE_CONFIRMATION"], UUID(uuidString: token) != nil else { return false }
        return !workbenchInitialized
    }
    func markLaunchReady() {
        workbenchInitialized = true
        guard !launchAcknowledged, let token = ProcessInfo.processInfo.environment["CAGE_UPDATE_CONFIRMATION"], UUID(uuidString: token) != nil,
              let data = try? JSONSerialization.data(withJSONObject: ["version": state["currentVersion"] as? String ?? ""]) else { return }
        do {
            try CageUpdateFiles.privateDirectory(root)
            try CageUpdateFiles.write(data, to: root.appendingPathComponent("launch-\(token).json"))
            launchAcknowledged = true
            change(["phase": "current", "message": "Super Cage 已更新至 \(state["currentVersion"] as? String ?? "")"])
        } catch { failure("更新已安装，但启动确认未能保存") }
    }
    private func change(_ values: [String: Any]) {
        if values["phase"] as? String == "current" { state.removeValue(forKey: "latestVersion") }
        if let phase = values["phase"] as? String {
            if values["blocked"] == nil { state.removeValue(forKey: "blocked") }
            // The sleep-preventing activity of a silent install ends as soon
            // as the updater is no longer working towards that install.
            if !["checking", "downloading", "downloaded", "verifying", "ready", "installing"].contains(phase) { endSilentActivity() }
        }
        for (key, value) in values { state[key] = value }
        onChange(state)
    }
    private func failure(_ message: String, retryAt: String = "", code: String = "transient") {
        // An unattended request that ends before the workbench's decision
        // is reported, so that the workbench does not hand out the same
        // files again and again.
        if let request = silentRequest, let stage = silentStage {
            try? CageUpdateFiles.write(CageUpdateDecision.silentOutcome(request: request, version: silentVersion, release: silentRelease, stage: stage, code: code, message: message),
                                       to: root.appendingPathComponent("silent-outcome.json"))
            silentStage = nil
        }
        endSilentActivity()
        change(["phase": "failed", "message": message, "retryable": true, "retryAt": retryAt])
    }
    private var cage: URL { bundleURL.appendingPathComponent("Contents/Resources/cage") }
    private func startDownload(checkOnly: Bool) {
        generation += 1; let operation = generation
        change(["phase": "checking", "message": "正在检查更新，优先使用主机网络", "receivedBytes": 0, "totalBytes": 0, "retryable": false, "retryAt": ""])
        let process = Process(); process.executableURL = cage
        // An unattended download names the files the workbench judged.
        if silentRequest != nil && !checkOnly { silentStage = "download" }
        process.arguments = ["app-update", checkOnly ? "check" : "download"] + (silentStage == "download" ? ["--release", silentRelease] : [])
        let pipe = Pipe(); process.standardOutput = pipe; process.standardError = FileHandle.nullDevice
        worker = process
        do { try process.run() } catch { worker = nil; failure("无法启动更新检查，请确认应用组件完整"); return }
        DispatchQueue.global(qos: .utility).async {
            var pending = Data(); var last: [String: Any]?
            while true {
                let chunk = pipe.fileHandleForReading.availableData
                if chunk.isEmpty { break }
                pending.append(chunk)
                while let end = pending.firstIndex(of: 10) {
                    if pending.distance(from: pending.startIndex, to: end) > 65536 { break }
                    let line = pending.prefix(upTo: end); pending.removeSubrange(...end)
                    guard let value = try? JSONSerialization.jsonObject(with: line) as? [String: Any] else { continue }
                    last = value
                    var visible = value; visible.removeValue(forKey: "archivePath"); visible.removeValue(forKey: "sha256")
                    DispatchQueue.main.async { if self.generation == operation { self.change(visible) } }
                }
                if pending.count > 65536 {
                    CageUpdateFiles.stop(process)
                    try? pipe.fileHandleForReading.close()
                    last = nil
                    break
                }
            }
            process.waitUntilExit()
            let result = last
            DispatchQueue.main.async {
                if self.worker === process { self.worker = nil }
                guard self.generation == operation else { return }
                if ["", "checking", "downloading"].contains(result?["phase"] as? String ?? "") {
                    self.failure("更新请求未完成，请重试")
                } else if process.terminationStatus != 0 {
                    self.failure(result?["message"] as? String ?? "更新请求未完成，请重试", retryAt: result?["retryAt"] as? String ?? "", code: result?["code"] as? String ?? "transient")
                } else if !checkOnly, let result, result["phase"] as? String == "downloaded" {
                    self.verifyDownload(result, operation: operation)
                }
            }
        }
    }
    private func verifyDownload(_ result: [String: Any], operation: Int) {
        guard let path = result["archivePath"] as? String, let hash = result["sha256"] as? String,
              let version = result["latestVersion"] as? String, hash.range(of: #"^[0-9a-f]{64}\z"#, options: .regularExpression) != nil else { failure("下载进程返回了无效安装包"); return }
        let archive = URL(fileURLWithPath: path).resolvingSymlinksInPath()
        let download = archive.deletingLastPathComponent()
        guard download.deletingLastPathComponent().path == root.resolvingSymlinksInPath().path,
              download.lastPathComponent.hasPrefix("download-"), archive.lastPathComponent == "Cage.dmg" else { failure("安装包路径不属于本次私有下载"); return }
        change(["phase": "verifying", "message": "正在验证 Apple 签名和应用内容", "retryable": false])
        if silentStage != nil { silentStage = "verify" }
        let task = CageUpdateValidation()
        validationTask = task
        DispatchQueue.global(qos: .userInitiated).async {
            defer {
                task.finish()
                DispatchQueue.main.async { if self.validationTask === task { self.validationTask = nil } }
            }
            let directory = self.root.appendingPathComponent("verified-" + UUID().uuidString, isDirectory: true)
            do {
                try task.checkCancellation()
                let team = try CageUpdateFiles.signingInfo(self.bundleURL, bundle: true)
                try CageUpdateFiles.privateDirectory(directory)
                let app = try CageUpdateFiles.extract(archive: archive, hash: hash, version: version, team: team, directory: directory, validation: task)
                try task.checkCancellation()
                try? FileManager.default.removeItem(at: archive.deletingLastPathComponent())
                DispatchQueue.main.async {
                    if self.generation != operation { try? FileManager.default.removeItem(at: directory); return }
                    self.prepared = (directory, app, version, team)
                    self.change(["phase": "ready", "message": "更新已下载并验证", "retryable": true])
                    self.beginInstallation()
                }
            } catch {
                try? FileManager.default.removeItem(at: directory)
                try? FileManager.default.removeItem(at: archive.deletingLastPathComponent())
                DispatchQueue.main.async { if self.generation == operation { self.failure(error.localizedDescription, code: "verification") } }
            }
        }
    }
    private func beginInstallation() {
        guard let prepared, installer == nil else { return }
        if silentRequest != nil { silentStage = "prepare" }
        change(["phase": "installing", "message": "正在准备安装更新", "retryable": false])
        let operation = generation
        let activates = silentRequest == nil
        let task = CageUpdateValidation()
        validationTask = task
        DispatchQueue.global(qos: .userInitiated).async {
            defer {
                task.finish()
                DispatchQueue.main.async { if self.validationTask === task { self.validationTask = nil } }
            }
            do {
                guard !self.bundleURL.path.hasPrefix("/Volumes/"), self.bundleURL.pathExtension == "app" else { throw CageUpdateError("请先将 Super Cage 安装到应用程序目录，再自动更新") }
                try CageUpdateFiles.verifyApp(prepared.app, version: prepared.version, team: prepared.team, validation: task)
                let helper = prepared.directory.appendingPathComponent("CageUpdateInstaller")
                let originalHelper = self.bundleURL.appendingPathComponent("Contents/Resources/CageUpdateInstaller")
                try? FileManager.default.removeItem(at: helper)
                try FileManager.default.copyItem(at: originalHelper, to: helper)
                _ = try CageUpdateFiles.signingInfo(helper, bundle: false, expectedTeam: prepared.team)
                let plan = CageUpdatePlan(version: prepared.version, team: prepared.team, target: self.bundleURL.path, candidate: prepared.app.path,
                    backup: prepared.directory.appendingPathComponent("previous.app").path, parentPID: ProcessInfo.processInfo.processIdentifier, resultPath: self.root.appendingPathComponent("last-result.json").path,
                    activates: activates)
                let planURL = prepared.directory.appendingPathComponent("install.json")
                try CageUpdateFiles.write(JSONEncoder().encode(plan), to: planURL)
                try task.checkCancellation()
                DispatchQueue.main.async { if self.generation == operation { self.launchInstaller(helper: helper, plan: planURL) } }
            } catch { DispatchQueue.main.async { if self.generation == operation { self.failure(error.localizedDescription) } } }
        }
    }
    private func launchInstaller(helper: URL, plan: URL) {
        let process = Process(); process.executableURL = helper; process.arguments = [plan.path]
        let input = Pipe(), output = Pipe(); process.standardInput = input; process.standardOutput = output; process.standardError = FileHandle.nullDevice
        installer = process; installerInput = input
        do { try process.run() } catch { installer = nil; installerInput = nil; failure("无法启动安全安装程序"); return }
        DispatchQueue.global(qos: .userInitiated).async {
            var data = Data()
            while data.count < 16384 {
                let byte = output.fileHandleForReading.readData(ofLength: 1)
                if byte.isEmpty || byte == Data([10]) { break }
                data.append(byte)
            }
            let response = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
            DispatchQueue.main.async {
                guard self.installer === process, !self.waitingForTermination else { return }
                if response?["status"] as? String == "ready" {
                    if self.askWorkbench || self.silentRequest != nil { self.prepareEnvironment() } else { self.prepareLegacy(stop: false) }
                }
                else { self.abortInstaller(); self.failure(response?["message"] as? String ?? "安全安装准备失败，原应用已保留") }
            }
        }
    }
    private func abortInstaller() {
        try? installerInput?.fileHandleForWriting.close()
        installerInput = nil
        if let helper = installer {
            CageUpdateFiles.stop(helper)
            DispatchQueue.global(qos: .utility).async {
                helper.waitUntilExit()
                DispatchQueue.main.async { if self.installer === helper { self.installer = nil } }
            }
        }
    }
    /// Asks the workbench "may I install now?". It decides under its
    /// operation lock, stops the environment in the same operation and exits;
    /// a refusal leaves everything running and nothing installed.
    private func prepareEnvironment() {
        guard let version = prepared?.version else { abortInstaller(); failure("更新任务已失效"); return }
        // From here the workbench decides and records the outcome itself.
        silentStage = nil
        change(["phase": "installing", "message": "正在确认没有会被中断的任务，并停止环境"])
        let arguments = CageUpdateDecision.arguments(version: version, silentRequest: silentRequest, confirmed: confirmed)
        DispatchQueue.global(qos: .userInitiated).async {
            do {
                let process = Process(); process.executableURL = self.cage; process.arguments = arguments
                let output = Pipe(); process.standardOutput = output; process.standardError = FileHandle.nullDevice
                try process.run()
                // Connecting (12 s), the workbench's decision and stop (150 s),
                // its exit (10 s) and releasing the gateway (10 s) fit inside.
                let expiration = DispatchWorkItem { CageUpdateFiles.stop(process) }
                DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 210, execute: expiration)
                let data = output.fileHandleForReading.readDataToEndOfFile(); process.waitUntilExit(); expiration.cancel()
                let outcome = CageUpdateDecision.outcome(data, exitStatus: process.terminationStatus)
                DispatchQueue.main.async {
                    guard !self.waitingForTermination else { return }
                    switch outcome {
                    case .prepared(let attempt):
                        // The environment is stopped and the workbench has exited. If
                        // the installer cannot go ahead, say so in the installer's own
                        // result file, so the next workbench restores the environment.
                        guard self.installer?.isRunning == true else {
                            self.abortInstaller()
                            self.recordAbandoned("安装程序已退出，原应用已保留", version: version, attempt: attempt)
                            self.failure("安装程序已退出，原应用已保留"); self.reconnect(); return
                        }
                        do {
                            try self.installerInput?.fileHandleForWriting.write(contentsOf: CageUpdateDecision.commitLine(attempt: attempt))
                            try self.installerInput?.fileHandleForWriting.close()
                            self.installationCommitted = true
                            self.change(["phase": "installing", "message": "正在安装并重启 Super Cage"])
                            self.quit()
                        } catch {
                            self.abortInstaller()
                            self.recordAbandoned("无法开始安装，原应用已保留", version: version, attempt: attempt)
                            self.failure("无法开始安装，原应用已保留"); self.reconnect()
                        }
                    case .blocked(let code, let message, let blockers):
                        // Nothing was stopped and the verified package stays ready.
                        // Reported as a retryable failure so every view offers retry.
                        self.abortInstaller()
                        self.change(["phase": "failed", "message": message, "blocked": ["code": code, "message": message, "blockers": blockers.map(\.value)], "retryable": true, "retryAt": ""])
                    case .abandoned(let attempt, let message):
                        // The environment was stopped for this attempt: close
                        // the record so that the workbench brings it back.
                        self.abortInstaller()
                        self.recordAbandoned(message, version: version, attempt: attempt)
                        self.failure(message); self.reconnect()
                    case .failed(let message):
                        self.abortInstaller(); self.failure(message); self.reconnect()
                    }
                }
            } catch { DispatchQueue.main.async { self.abortInstaller(); self.failure(error.localizedDescription) } }
        }
    }

    /// Silent mode: the workbench writes updates/silent-request.json when it
    /// has decided the computer is idle. Watching the directory costs nothing
    /// until a file changes; nothing here polls.
    func watchSilentRequests() {
        guard silentWatch == nil, (try? CageUpdateFiles.privateDirectory(root)) != nil else { return }
        let descriptor = open(root.path, O_EVTONLY)
        guard descriptor >= 0 else { return }
        let source = DispatchSource.makeFileSystemObjectSource(fileDescriptor: descriptor, eventMask: [.write, .rename], queue: .main)
        source.setEventHandler { [weak self] in self?.silentRequestChanged() }
        source.setCancelHandler { close(descriptor) }
        silentWatch = source
        source.resume()
        silentRequestChanged()
    }
    private func silentRequestChanged() {
        guard !busyInstalling, !waitingForTermination, !installationCommitted,
              CageUpdateDecision.silentMode(try? Data(contentsOf: root.appendingPathComponent("policy.json"))),
              let current = state["currentVersion"] as? String,
              let request = CageUpdateDecision.silentRequest(try? Data(contentsOf: root.appendingPathComponent("silent-request.json")), current: current),
              request.id != silentRequest else { return }
        // The workbench's own rule decides whether silent mode exists on this
        // installation (the real-machine gate among others). Until it says
        // yes, a request file, left over or forged, starts nothing: no
        // download, no verification, no helper. It is removed instead.
        guard silentGateAnswer == request.id else {
            guard !silentGateAsking else { return }
            silentGateAsking = true
            let control = bundleURL.appendingPathComponent("Contents/Resources/cage").path
            DispatchQueue.global(qos: .utility).async {
                let answer = try? CageUpdateFiles.run(control, ["app-update", "silent-available"], timeout: 10)
                DispatchQueue.main.async {
                    self.silentGateAsking = false
                    if CageUpdateDecision.silentAvailable(answer) { self.silentGateAnswer = request.id; self.silentRequestChanged() }
                    else { try? FileManager.default.removeItem(at: self.root.appendingPathComponent("silent-request.json")) }
                }
            }
            return
        }
        // A verified package of another version is not what was asked for.
        if let held = prepared, CageUpdateDecision.dropsPrepared(version: held.version, for: request.version) {
            try? FileManager.default.removeItem(at: held.directory)
            prepared = nil
        }
        confirmed = []; silentRequest = request.id
        silentVersion = request.version; silentRelease = request.release; silentStage = nil
        // Keep the Mac awake for the unattended install; released on any failure.
        silentActivity = ProcessInfo.processInfo.beginActivity(options: [.idleSystemSleepDisabled, .suddenTerminationDisabled], reason: "Super Cage 正在空闲时自动升级")
        _ = dispatch("install")
        if !busyInstalling { endSilentActivity(); silentRequest = nil }
    }
    private func recordAbandoned(_ message: String, version: String, attempt: String) {
        var result: [String: Any] = ["success": false, "message": message, "version": version]
        if !attempt.isEmpty { result["attempt"] = attempt }
        if let data = try? JSONSerialization.data(withJSONObject: result) { _ = CageUpdateFiles.writeResult(data, primary: root.appendingPathComponent("last-result.json")) }
    }
    /// The earlier stop-and-handoff path, for a page without the confirmation.
    private func prepareLegacy(stop: Bool) {
        change(["phase": "installing", "message": stop ? "正在停止环境，准备安装" : "正在检查环境是否可安全更新"])
        DispatchQueue.global(qos: .userInitiated).async {
            do {
                let arguments = ["prepare-update"] + (stop ? ["--stop"] : []) + ["--json"]
                let process = Process(); process.executableURL = self.cage; process.arguments = arguments
                let output = Pipe(); process.standardOutput = output; process.standardError = FileHandle.nullDevice
                try process.run()
                let expiration = DispatchWorkItem { CageUpdateFiles.stop(process) }
                DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 180, execute: expiration)
                let data = output.fileHandleForReading.readDataToEndOfFile(); process.waitUntilExit(); expiration.cancel()
                guard data.count <= 16384, let result = try JSONSerialization.jsonObject(with: data) as? [String: Any] else { throw CageUpdateError("无法确认环境已停止") }
                DispatchQueue.main.async {
                    guard !self.waitingForTermination else { return }
                    switch result["status"] as? String {
                    case "prepared" where process.terminationStatus == 0:
                        guard self.installer?.isRunning == true else { self.abortInstaller(); self.failure("安装程序已退出，原应用已保留"); self.reconnect(); return }
                        do {
                            try self.installerInput?.fileHandleForWriting.write(contentsOf: Data("COMMIT\n".utf8))
                            try self.installerInput?.fileHandleForWriting.close()
                            self.installationCommitted = true
                            self.change(["phase": "installing", "message": "正在安装并重启 Super Cage"])
                            self.quit()
                        } catch { self.abortInstaller(); self.failure("无法开始安装，原应用已保留"); self.reconnect() }
                    case "stop_required" where !stop:
                        self.prepareLegacy(stop: true)
                    default:
                        self.abortInstaller(); self.failure(result["message"] as? String ?? "环境未能安全停止，更新未安装")
                    }
                }
            } catch { DispatchQueue.main.async { self.abortInstaller(); self.failure(error.localizedDescription) } }
        }
    }
    private func endSilentActivity() {
        if let silentActivity { ProcessInfo.processInfo.endActivity(silentActivity) }
        silentActivity = nil
    }

}
