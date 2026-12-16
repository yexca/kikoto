import Foundation

/// A readable file handle that keeps any security-scoped resource active until closed.
final class OfflineReadHandle {
    let fileHandle: FileHandle
    let size: Int64
    private let lock = NSLock()
    private var closed = false
    private var onClose: (() -> Void)?

    init(fileHandle: FileHandle, size: Int64, onClose: (() -> Void)? = nil) {
        self.fileHandle = fileHandle
        self.size = size
        self.onClose = onClose
    }

    func close() {
        lock.lock()
        guard !closed else {
            lock.unlock()
            return
        }
        closed = true
        let cleanup = onClose
        onClose = nil
        lock.unlock()
        try? fileHandle.close()
        cleanup?()
    }

    deinit {
        close()
    }
}

/// A writable file handle that keeps any security-scoped resource active until closed.
final class OfflineWriteHandle {
    let fileHandle: FileHandle
    private let lock = NSLock()
    private var closed = false
    private var onClose: (() -> Void)?

    init(fileHandle: FileHandle, onClose: (() -> Void)? = nil) {
        self.fileHandle = fileHandle
        self.onClose = onClose
    }

    func write(_ data: Data) throws {
        try fileHandle.write(contentsOf: data)
    }

    func synchronize() throws {
        try fileHandle.synchronize()
    }

    func close() {
        lock.lock()
        guard !closed else {
            lock.unlock()
            return
        }
        closed = true
        let cleanup = onClose
        onClose = nil
        lock.unlock()
        try? fileHandle.close()
        cleanup?()
    }

    deinit {
        close()
    }
}

/// One storage location for offline downloads. Paths are relative to the
/// location's `Kikoto/` folder and use `/` between segments.
protocol OfflineRoot: AnyObject {
    func available() -> Bool
    func freeBytes() -> Int64?
    func listFolders() throws -> [String]
    /// The names directly in the folder at `path`, hidden ones included, or nil when there is no such folder.
    func list(_ path: String) throws -> [String]?
    func find(parent: String, name: String) throws -> String?
    func createFile(parent: String, name: String) throws -> String
    func rename(path: String, newName: String) throws -> String
    func delete(_ path: String) throws
    func length(_ path: String) throws -> Int64
    func readFileData(_ path: String, maxBytes: Int) throws -> Data?
    func writeFileAtomically(parent: String, name: String, data: Data) throws
    func openReadHandle(_ path: String) throws -> OfflineReadHandle
    func openWriteHandle(_ path: String, offset: Int64) throws -> OfflineWriteHandle
    func withWriteFileHandle<T>(_ path: String, offset: Int64, _ body: (FileHandle) throws -> T) throws -> T
}

/// Shared filesystem operations on a `Kikoto/` directory URL.
enum OfflineDirectoryIO {
    static func freeBytes(for url: URL) -> Int64? {
        let fm = FileManager.default
        var probe = url
        while !fm.fileExists(atPath: probe.path) {
            let parent = probe.deletingLastPathComponent()
            if parent.path == probe.path { return nil }
            probe = parent
        }
        if let values = try? probe.resourceValues(forKeys: [.volumeAvailableCapacityForImportantUsageKey, .volumeAvailableCapacityKey]) {
            if let important = values.volumeAvailableCapacityForImportantUsage, important > 0 {
                return important
            }
            if let regular = values.volumeAvailableCapacity, regular > 0 {
                return Int64(regular)
            }
        }
        return nil
    }

    static func resolveFile(base: URL, relativePath: String) throws -> URL {
        guard OfflinePaths.isSafeRelativePath(relativePath) else {
            throw OfflineError(OfflineError.io, "Unsafe offline path.")
        }
        var url = base
        for segment in relativePath.split(separator: "/") {
            url.appendPathComponent(String(segment))
        }
        return url
    }

    static func listFolders(base: URL) throws -> [String] {
        let fm = FileManager.default
        var isDir: ObjCBool = false
        guard fm.fileExists(atPath: base.path, isDirectory: &isDir), isDir.boolValue else {
            return []
        }
        let items = try fm.contentsOfDirectory(
            at: base,
            includingPropertiesForKeys: [.isDirectoryKey],
            options: [.skipsHiddenFiles]
        )
        var result: [String] = []
        for item in items {
            if (try? item.resourceValues(forKeys: [.isDirectoryKey]).isDirectory) == true {
                result.append(item.lastPathComponent)
            }
        }
        return result
    }

    static func list(base: URL, path: String) throws -> [String]? {
        let url = try resolveFile(base: base, relativePath: path)
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: url.path, isDirectory: &isDir), isDir.boolValue else { return nil }
        return try FileManager.default.contentsOfDirectory(atPath: url.path)
    }

    static func find(base: URL, parent: String, name: String) throws -> String? {
        let path = OfflinePaths.join(parent, name)
        let url = try resolveFile(base: base, relativePath: path)
        return FileManager.default.fileExists(atPath: url.path) ? path : nil
    }

    static func createFile(base: URL, parent: String, name: String, excludeBackup: Bool) throws -> String {
        let path = OfflinePaths.join(parent, name)
        let url = try resolveFile(base: base, relativePath: path)
        let fm = FileManager.default
        let dir = url.deletingLastPathComponent()
        if !fm.fileExists(atPath: dir.path) {
            try fm.createDirectory(at: dir, withIntermediateDirectories: true)
            if excludeBackup { OfflineMetadataFiles.excludeFromBackup(base) }
        }
        if !fm.fileExists(atPath: url.path) {
            guard fm.createFile(atPath: url.path, contents: nil) else {
                throw OfflineError(OfflineError.io, "Could not create an offline file.")
            }
        }
        return path
    }

    static func rename(base: URL, path: String, newName: String) throws -> String {
        let source = try resolveFile(base: base, relativePath: path)
        let destPath = OfflinePaths.join(OfflinePaths.parentOf(path), newName)
        let dest = try resolveFile(base: base, relativePath: destPath)
        let fm = FileManager.default
        if fm.fileExists(atPath: dest.path) {
            do {
                _ = try fm.replaceItemAt(dest, withItemAt: source)
                return destPath
            } catch {
                try fm.removeItem(at: dest)
            }
        }
        try fm.moveItem(at: source, to: dest)
        return destPath
    }

    static func delete(base: URL, path: String) throws {
        let url = try resolveFile(base: base, relativePath: path)
        let fm = FileManager.default
        guard fm.fileExists(atPath: url.path) else { return }
        try fm.removeItem(at: url)
    }

    static func length(base: URL, path: String) throws -> Int64 {
        let url = try resolveFile(base: base, relativePath: path)
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: url.path, isDirectory: &isDir), !isDir.boolValue else {
            return -1
        }
        let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
        return (attrs[.size] as? NSNumber)?.int64Value ?? -1
    }

    static func readFileData(base: URL, path: String, maxBytes: Int) throws -> Data? {
        let url = try resolveFile(base: base, relativePath: path)
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: url.path, isDirectory: &isDir), !isDir.boolValue else {
            return nil
        }
        let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
        let size = (attrs[.size] as? NSNumber)?.intValue ?? 0
        if size > maxBytes { return nil }
        return try Data(contentsOf: url)
    }

    static func writeFileAtomically(base: URL, parent: String, name: String, data: Data, excludeBackup: Bool) throws {
        let tmpPath = try createFile(base: base, parent: parent, name: name + OfflinePaths.tmpSuffix, excludeBackup: excludeBackup)
        let tmpURL = try resolveFile(base: base, relativePath: tmpPath)
        try data.write(to: tmpURL, options: [])
        if let handle = try? FileHandle(forUpdating: tmpURL) {
            try? handle.synchronize()
            try? handle.close()
        }
        _ = try rename(base: base, path: tmpPath, newName: name)
    }

    static func withWriteFileHandle<T>(base: URL, path: String, offset: Int64, _ body: (FileHandle) throws -> T) throws -> T {
        let url = try resolveFile(base: base, relativePath: path)
        let handle = try FileHandle(forUpdating: url)
        defer { try? handle.close() }
        try handle.truncate(atOffset: UInt64(max(0, offset)))
        try handle.seek(toOffset: UInt64(max(0, offset)))
        return try body(handle)
    }
}

/// App private storage under `Application Support/Kikoto/`, excluded from backups.
final class LocalFileOfflineRoot: OfflineRoot {
    let baseURL: URL

    init(baseURL: URL) {
        self.baseURL = baseURL
        let fm = FileManager.default
        if !fm.fileExists(atPath: baseURL.path) {
            try? fm.createDirectory(at: baseURL, withIntermediateDirectories: true)
        }
        OfflineMetadataFiles.excludeFromBackup(baseURL)
    }

    func available() -> Bool {
        let fm = FileManager.default
        let parent = baseURL.deletingLastPathComponent()
        var isDir: ObjCBool = false
        if fm.fileExists(atPath: parent.path, isDirectory: &isDir), isDir.boolValue {
            return true
        }
        do {
            try fm.createDirectory(at: parent, withIntermediateDirectories: true)
            return true
        } catch {
            return false
        }
    }

    func freeBytes() -> Int64? {
        OfflineDirectoryIO.freeBytes(for: baseURL)
    }

    func listFolders() throws -> [String] {
        guard available() else { throw OfflineError(OfflineError.locationUnavailable, "Offline location is unavailable.") }
        return try OfflineDirectoryIO.listFolders(base: baseURL)
    }

    func list(_ path: String) throws -> [String]? {
        try OfflineDirectoryIO.list(base: baseURL, path: path)
    }

    func find(parent: String, name: String) throws -> String? {
        try OfflineDirectoryIO.find(base: baseURL, parent: parent, name: name)
    }

    func createFile(parent: String, name: String) throws -> String {
        try OfflineDirectoryIO.createFile(base: baseURL, parent: parent, name: name, excludeBackup: true)
    }

    func rename(path: String, newName: String) throws -> String {
        try OfflineDirectoryIO.rename(base: baseURL, path: path, newName: newName)
    }

    func delete(_ path: String) throws {
        try OfflineDirectoryIO.delete(base: baseURL, path: path)
    }

    func length(_ path: String) throws -> Int64 {
        try OfflineDirectoryIO.length(base: baseURL, path: path)
    }

    func readFileData(_ path: String, maxBytes: Int) throws -> Data? {
        try OfflineDirectoryIO.readFileData(base: baseURL, path: path, maxBytes: maxBytes)
    }

    func writeFileAtomically(parent: String, name: String, data: Data) throws {
        try OfflineDirectoryIO.writeFileAtomically(base: baseURL, parent: parent, name: name, data: data, excludeBackup: true)
    }

    func openReadHandle(_ path: String) throws -> OfflineReadHandle {
        let url = try OfflineDirectoryIO.resolveFile(base: baseURL, relativePath: path)
        let size = try OfflineDirectoryIO.length(base: baseURL, path: path)
        guard size >= 0 else { throw OfflineError(OfflineError.io, "Offline file not found.") }
        let handle = try FileHandle(forReadingFrom: url)
        return OfflineReadHandle(fileHandle: handle, size: size)
    }

    func openWriteHandle(_ path: String, offset: Int64) throws -> OfflineWriteHandle {
        let url = try OfflineDirectoryIO.resolveFile(base: baseURL, relativePath: path)
        let handle = try FileHandle(forUpdating: url)
        do {
            try handle.truncate(atOffset: UInt64(max(0, offset)))
            try handle.seek(toOffset: UInt64(max(0, offset)))
        } catch {
            try? handle.close()
            throw error
        }
        return OfflineWriteHandle(fileHandle: handle)
    }

    func withWriteFileHandle<T>(_ path: String, offset: Int64, _ body: (FileHandle) throws -> T) throws -> T {
        try OfflineDirectoryIO.withWriteFileHandle(base: baseURL, path: path, offset: offset, body)
    }
}

/// Persists security-scoped bookmarks for user-picked folders under `Application Support/offline/bookmarks.json`.
final class OfflineBookmarkStore {
    private static let version = 1
    private static let uriPrefix = "ios-folder:"

    private struct Entry {
        var bookmarkBase64: String
        var label: String
    }

    private let fileURL: URL
    private let lock = NSLock()
    private var loaded = false
    private var entries: [String: Entry] = [:]

    init(directory: URL) {
        self.fileURL = directory.appendingPathComponent("bookmarks.json")
    }

    func add(folderURL: URL) throws -> (uri: String, label: String) {
        let accessed = folderURL.startAccessingSecurityScopedResource()
        defer { if accessed { folderURL.stopAccessingSecurityScopedResource() } }

        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: folderURL.path, isDirectory: &isDir), isDir.boolValue else {
            throw OfflineError(OfflineError.locationUnavailable, "The selected folder cannot be accessed.")
        }
        if let values = try? folderURL.resourceValues(forKeys: [.volumeIsReadOnlyKey]), values.volumeIsReadOnly == true {
            throw OfflineError(OfflineError.locationUnavailable, "The selected folder is read-only.")
        }
        let bookmarkData: Data
        do {
            bookmarkData = try folderURL.bookmarkData(
                options: .minimalBookmark,
                includingResourceValuesForKeys: nil,
                relativeTo: nil
            )
        } catch {
            throw OfflineError(OfflineError.locationUnavailable, "The folder permission could not be saved.")
        }

        let label = (try? folderURL.resourceValues(forKeys: [.localizedNameKey]).localizedName)
            ?? folderURL.lastPathComponent
        let standardizedPath = folderURL.standardizedFileURL.path

        lock.lock()
        defer { lock.unlock() }
        loadLocked()

        // Reuse an existing opaque identifier if this folder was already granted.
        var matchedUri: String?
        for (uri, entry) in entries {
            if let existingURL = resolveDataLocked(entry.bookmarkBase64),
               existingURL.standardizedFileURL.path == standardizedPath {
                matchedUri = uri
                break
            }
        }
        let uri = matchedUri ?? "\(Self.uriPrefix)\(OfflinePaths.fullHash(standardizedPath).prefix(24))"
        entries[uri] = Entry(bookmarkBase64: bookmarkData.base64EncodedString(), label: label)
        saveLocked()
        return (uri, label)
    }

    func contains(uri: String) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        loadLocked()
        return entries[uri] != nil
    }

    func grantedTrees() -> [(uri: String, label: String)] {
        lock.lock()
        defer { lock.unlock() }
        loadLocked()
        return entries.map { ($0.key, $0.value.label) }
    }

    func release(uri: String) {
        lock.lock()
        defer { lock.unlock() }
        loadLocked()
        guard entries.removeValue(forKey: uri) != nil else { return }
        saveLocked()
    }

    func resolve(uri: String) -> URL? {
        lock.lock()
        loadLocked()
        guard let entry = entries[uri], let data = Data(base64Encoded: entry.bookmarkBase64) else {
            lock.unlock()
            return nil
        }
        lock.unlock()

        var isStale = false
        guard let url = try? URL(
            resolvingBookmarkData: data,
            options: [],
            relativeTo: nil,
            bookmarkDataIsStale: &isStale
        ) else {
            return nil
        }

        if isStale {
            let accessed = url.startAccessingSecurityScopedResource()
            defer { if accessed { url.stopAccessingSecurityScopedResource() } }
            if let refreshed = try? url.bookmarkData(
                options: .minimalBookmark,
                includingResourceValuesForKeys: nil,
                relativeTo: nil
            ) {
                lock.lock()
                if var current = entries[uri] {
                    current.bookmarkBase64 = refreshed.base64EncodedString()
                    entries[uri] = current
                    saveLocked()
                }
                lock.unlock()
            }
        }
        return url
    }

    private func resolveDataLocked(_ base64: String) -> URL? {
        guard let data = Data(base64Encoded: base64) else { return nil }
        var isStale = false
        return try? URL(resolvingBookmarkData: data, options: [], relativeTo: nil, bookmarkDataIsStale: &isStale)
    }

    private func loadLocked() {
        guard !loaded else { return }
        loaded = true
        guard let json = OfflineMetadataFiles.readPrivate(from: fileURL, parse: OfflineJson.parseObject),
              let version = OfflineJson.int64(json, "version"), version == Int64(Self.version),
              let rawMap = OfflineJson.object(json, "bookmarks")
        else { return }
        for (uri, raw) in rawMap {
            guard let item = raw as? [String: Any],
                  let bookmark = OfflineJson.string(item, "bookmark"), !bookmark.isEmpty
            else { continue }
            let label = OfflineJson.string(item, "label", default: "")
            entries[uri] = Entry(bookmarkBase64: bookmark, label: label)
        }
    }

    private func saveLocked() {
        var map: [String: Any] = [:]
        for (uri, entry) in entries {
            map[uri] = ["bookmark": entry.bookmarkBase64, "label": entry.label]
        }
        let payload: [String: Any] = ["version": Self.version, "bookmarks": map]
        if let data = try? OfflineJson.serialize(payload) {
            try? OfflineMetadataFiles.writePrivate(to: fileURL, data: data)
        }
    }
}

/// User-picked folder accessed via a security-scoped bookmark; stores works under `<folder>/Kikoto/`.
final class SecurityScopedFolderRoot: OfflineRoot {
    private static let folderName = "Kikoto"
    private let uri: String
    private let bookmarks: OfflineBookmarkStore

    init(uri: String, bookmarks: OfflineBookmarkStore) {
        self.uri = uri
        self.bookmarks = bookmarks
    }

    private func withScopedBase<T>(_ body: (URL) throws -> T) throws -> T {
        guard let folderURL = bookmarks.resolve(uri: uri) else {
            throw OfflineError(OfflineError.locationUnavailable, "The download folder is unavailable.")
        }
        let accessed = folderURL.startAccessingSecurityScopedResource()
        defer { if accessed { folderURL.stopAccessingSecurityScopedResource() } }

        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: folderURL.path, isDirectory: &isDir), isDir.boolValue else {
            throw OfflineError(OfflineError.locationUnavailable, "The download folder is unavailable.")
        }
        let baseURL = folderURL.appendingPathComponent(Self.folderName, isDirectory: true)
        return try body(baseURL)
    }

    func available() -> Bool {
        guard let folderURL = bookmarks.resolve(uri: uri) else { return false }
        let accessed = folderURL.startAccessingSecurityScopedResource()
        defer { if accessed { folderURL.stopAccessingSecurityScopedResource() } }
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: folderURL.path, isDirectory: &isDir), isDir.boolValue else {
            return false
        }
        if let values = try? folderURL.resourceValues(forKeys: [.volumeIsReadOnlyKey]), values.volumeIsReadOnly == true {
            return false
        }
        return FileManager.default.isReadableFile(atPath: folderURL.path)
    }

    func freeBytes() -> Int64? {
        guard let folderURL = bookmarks.resolve(uri: uri) else { return nil }
        let accessed = folderURL.startAccessingSecurityScopedResource()
        defer { if accessed { folderURL.stopAccessingSecurityScopedResource() } }
        return OfflineDirectoryIO.freeBytes(for: folderURL)
    }

    func listFolders() throws -> [String] {
        try withScopedBase { base in
            try OfflineDirectoryIO.listFolders(base: base)
        }
    }

    func list(_ path: String) throws -> [String]? {
        try withScopedBase { base in
            try OfflineDirectoryIO.list(base: base, path: path)
        }
    }

    func find(parent: String, name: String) throws -> String? {
        try withScopedBase { base in
            try OfflineDirectoryIO.find(base: base, parent: parent, name: name)
        }
    }

    func createFile(parent: String, name: String) throws -> String {
        try withScopedBase { base in
            try OfflineDirectoryIO.createFile(base: base, parent: parent, name: name, excludeBackup: false)
        }
    }

    func rename(path: String, newName: String) throws -> String {
        try withScopedBase { base in
            try OfflineDirectoryIO.rename(base: base, path: path, newName: newName)
        }
    }

    func delete(_ path: String) throws {
        try withScopedBase { base in
            try OfflineDirectoryIO.delete(base: base, path: path)
        }
    }

    func length(_ path: String) throws -> Int64 {
        try withScopedBase { base in
            try OfflineDirectoryIO.length(base: base, path: path)
        }
    }

    func readFileData(_ path: String, maxBytes: Int) throws -> Data? {
        try withScopedBase { base in
            try OfflineDirectoryIO.readFileData(base: base, path: path, maxBytes: maxBytes)
        }
    }

    func writeFileAtomically(parent: String, name: String, data: Data) throws {
        try withScopedBase { base in
            try OfflineDirectoryIO.writeFileAtomically(base: base, parent: parent, name: name, data: data, excludeBackup: false)
        }
    }

    func openReadHandle(_ path: String) throws -> OfflineReadHandle {
        guard let folderURL = bookmarks.resolve(uri: uri) else {
            throw OfflineError(OfflineError.locationUnavailable, "The download folder is unavailable.")
        }
        let accessed = folderURL.startAccessingSecurityScopedResource()
        do {
            var isDir: ObjCBool = false
            guard FileManager.default.fileExists(atPath: folderURL.path, isDirectory: &isDir), isDir.boolValue else {
                throw OfflineError(OfflineError.locationUnavailable, "The download folder is unavailable.")
            }
            let base = folderURL.appendingPathComponent(Self.folderName, isDirectory: true)
            let url = try OfflineDirectoryIO.resolveFile(base: base, relativePath: path)
            let size = try OfflineDirectoryIO.length(base: base, path: path)
            guard size >= 0 else {
                throw OfflineError(OfflineError.io, "Offline file not found.")
            }
            let handle = try FileHandle(forReadingFrom: url)
            return OfflineReadHandle(fileHandle: handle, size: size) {
                if accessed { folderURL.stopAccessingSecurityScopedResource() }
            }
        } catch {
            if accessed { folderURL.stopAccessingSecurityScopedResource() }
            throw error
        }
    }

    func openWriteHandle(_ path: String, offset: Int64) throws -> OfflineWriteHandle {
        guard let folderURL = bookmarks.resolve(uri: uri) else {
            throw OfflineError(OfflineError.locationUnavailable, "The download folder is unavailable.")
        }
        let accessed = folderURL.startAccessingSecurityScopedResource()
        do {
            var isDir: ObjCBool = false
            guard FileManager.default.fileExists(atPath: folderURL.path, isDirectory: &isDir), isDir.boolValue else {
                throw OfflineError(OfflineError.locationUnavailable, "The download folder is unavailable.")
            }
            let base = folderURL.appendingPathComponent(Self.folderName, isDirectory: true)
            let url = try OfflineDirectoryIO.resolveFile(base: base, relativePath: path)
            let handle = try FileHandle(forUpdating: url)
            do {
                try handle.truncate(atOffset: UInt64(max(0, offset)))
                try handle.seek(toOffset: UInt64(max(0, offset)))
            } catch {
                try? handle.close()
                throw error
            }
            return OfflineWriteHandle(fileHandle: handle) {
                if accessed { folderURL.stopAccessingSecurityScopedResource() }
            }
        } catch {
            if accessed { folderURL.stopAccessingSecurityScopedResource() }
            throw error
        }
    }

    func withWriteFileHandle<T>(_ path: String, offset: Int64, _ body: (FileHandle) throws -> T) throws -> T {
        try withScopedBase { base in
            try OfflineDirectoryIO.withWriteFileHandle(base: base, path: path, offset: offset, body)
        }
    }
}
