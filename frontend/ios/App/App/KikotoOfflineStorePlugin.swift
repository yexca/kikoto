import Capacitor
import Foundation
import UIKit
import UniformTypeIdentifiers

/// Offline downloads for the web app: storage locations, the download queue,
/// moves, and downloaded works. Mirrors Android's `KikotoOfflineStorePlugin`.
@objc(KikotoOfflineStorePlugin)
public class KikotoOfflineStorePlugin: CAPPlugin, CAPBridgedPlugin, UIDocumentPickerDelegate {
    public let identifier = "KikotoOfflineStorePlugin"
    public let jsName = "KikotoOfflineStore"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "locations", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "pickTree", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "setLocation", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "options", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "setOptions", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "setOwner", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "enqueue", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "pause", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "resume", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "remove", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "list", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "work", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "remap", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "setServerUnavailable", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "move", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "cancelMove", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "usage", returnType: CAPPluginReturnPromise),
    ]

    private static let optionNames = ["hideFromMedia", "wifiOnly", "manualOffline", "readLocal"]

    private let store = KikotoOfflineStore.shared
    private let workQueue = DispatchQueue(label: "com.yexca.kikoto.offline.plugin", qos: .userInitiated)
    // Touched only on the main queue.
    private var pendingPickerCall: CAPPluginCall?

    override public func load() {
        store.setListener { [weak self] event, data in
            self?.notifyListeners(event, data: data)
        }
        store.resumePendingWork()
    }

    deinit {
        store.setListener(nil)
    }

    @objc func locations(_ call: CAPPluginCall) {
        workQueue.async {
            call.resolve(self.store.library.locations())
        }
    }

    @objc func pickTree(_ call: CAPPluginCall) {
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            if self.pendingPickerCall != nil {
                call.reject("A folder picker is already open.", OfflineError.busy)
                return
            }
            guard let presenter = self.bridge?.viewController else {
                call.reject("Unable to open the folder picker.", OfflineError.locationUnavailable)
                return
            }
            self.pendingPickerCall = call
            let picker = UIDocumentPickerViewController(forOpeningContentTypes: [.folder])
            picker.allowsMultipleSelection = false
            picker.delegate = self
            presenter.present(picker, animated: true)
        }
    }

    public func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
        let call = pendingPickerCall
        pendingPickerCall = nil
        guard let call else { return }
        guard let folderURL = urls.first else {
            call.resolve()
            return
        }
        workQueue.async {
            do {
                let (uri, label) = try self.store.bookmarks.add(folderURL: folderURL)
                let contract = self.store.library.addTree(uri: uri, label: label)
                call.resolve(contract)
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("The folder could not be kept.", OfflineError.locationUnavailable)
            }
        }
    }

    public func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) {
        let call = pendingPickerCall
        pendingPickerCall = nil
        call?.resolve()
    }

    @objc func setLocation(_ call: CAPPluginCall) {
        let data = rawOptions(call)
        let location = (data["location"] as? [String: Any]) ?? data
        workQueue.async {
            do {
                try self.store.library.setLocation(location)
                call.resolve()
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not change download location.", OfflineError.io)
            }
        }
    }

    @objc func options(_ call: CAPPluginCall) {
        workQueue.async {
            call.resolve(self.store.library.options())
        }
    }

    @objc func setOptions(_ call: CAPPluginCall) {
        let data = rawOptions(call)
        let options = (data["options"] as? [String: Any]) ?? data
        var values: [Bool?] = [nil, nil, nil, nil]
        for (index, name) in Self.optionNames.enumerated() {
            guard options[name] != nil else { continue }
            guard let boolVal = OfflineJson.bool(options, name) else {
                call.reject("Options are true or false.", OfflineError.invalidRequest)
                return
            }
            values[index] = boolVal
        }
        workQueue.async {
            self.store.library.setOptions(
                hideFromMedia: values[0],
                wifiOnly: values[1],
                manualOffline: values[2],
                readLocal: values[3]
            )
            call.resolve()
        }
    }

    @objc func setOwner(_ call: CAPPluginCall) {
        let data = rawOptions(call)
        let ownerObj: [String: Any]?
        if let rawOwner = data["owner"] {
            if rawOwner is NSNull {
                ownerObj = nil
            } else if let dict = rawOwner as? [String: Any] {
                ownerObj = dict
            } else {
                call.reject("Invalid owner.", OfflineError.invalidRequest)
                return
            }
        } else if data["serverUrl"] != nil {
            ownerObj = data
        } else {
            ownerObj = nil
        }

        let parsedOwner = ownerObj.flatMap { OfflineRecord.Owner.parse($0) }
        if ownerObj != nil && parsedOwner == nil {
            call.reject("Invalid owner.", OfflineError.invalidRequest)
            return
        }
        workQueue.async {
            self.store.library.setOwner(parsedOwner)
            call.resolve()
        }
    }

    @objc func enqueue(_ call: CAPPluginCall) {
        let data = rawOptions(call)
        let request = (data["request"] as? [String: Any]) ?? data
        workQueue.async {
            do {
                try self.store.library.enqueue(request)
                call.resolve()
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not enqueue download.", OfflineError.io)
            }
        }
    }

    @objc func pause(_ call: CAPPluginCall) {
        workQueue.async {
            do {
                let code = try self.requireCode(call)
                try self.store.library.pause(code)
                call.resolve()
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not pause download.", OfflineError.io)
            }
        }
    }

    @objc func resume(_ call: CAPPluginCall) {
        workQueue.async {
            do {
                let code = try self.requireCode(call)
                try self.store.library.resume(code)
                call.resolve()
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not resume download.", OfflineError.io)
            }
        }
    }

    @objc func remove(_ call: CAPPluginCall) {
        workQueue.async {
            do {
                let code = try self.requireCode(call)
                try self.store.library.remove(code)
                call.resolve()
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not delete download.", OfflineError.io)
            }
        }
    }

    @objc func list(_ call: CAPPluginCall) {
        workQueue.async {
            call.resolve(self.store.library.list())
        }
    }

    @objc func work(_ call: CAPPluginCall) {
        workQueue.async {
            do {
                let code = try self.requireCode(call)
                call.resolve(self.store.library.work(code))
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not read offline work.", OfflineError.io)
            }
        }
    }

    @objc func remap(_ call: CAPPluginCall) {
        let data = rawOptions(call)
        workQueue.async {
            do {
                let code = try self.requireCode(call)
                try self.store.library.remap(
                    code: code,
                    mappingValue: OfflineJson.object(data, "mapping"),
                    detail: data["detail"]
                )
                call.resolve()
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not remap offline work.", OfflineError.io)
            }
        }
    }

    @objc func setServerUnavailable(_ call: CAPPluginCall) {
        let data = rawOptions(call)
        if let rawServer = data["serverUrl"], !(rawServer is NSNull), !(rawServer is String) {
            call.reject("Invalid server address.", OfflineError.invalidRequest)
            return
        }
        let serverUrl = OfflineJson.string(data, "serverUrl")
        workQueue.async {
            do {
                let code = try self.requireCode(call)
                try self.store.library.setServerUnavailable(code: code, serverUrl: serverUrl)
                call.resolve()
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not update server availability.", OfflineError.io)
            }
        }
    }

    @objc func move(_ call: CAPPluginCall) {
        let data = rawOptions(call)
        workQueue.async {
            do {
                let code = try self.requireCode(call)
                guard let location = OfflineJson.object(data, "location") else {
                    throw OfflineError(OfflineError.invalidRequest, "A move needs its target location.")
                }
                try self.store.library.move(code: code, requested: location)
                call.resolve()
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not move download.", OfflineError.io)
            }
        }
    }

    @objc func cancelMove(_ call: CAPPluginCall) {
        workQueue.async {
            do {
                let code = try self.requireCode(call)
                try self.store.library.cancelMove(code)
                call.resolve()
            } catch let error as OfflineError {
                call.reject(error.message, error.code)
            } catch {
                call.reject("Could not cancel move.", OfflineError.io)
            }
        }
    }

    @objc func usage(_ call: CAPPluginCall) {
        workQueue.async {
            call.resolve(self.store.library.usage())
        }
    }

    private func rawOptions(_ call: CAPPluginCall) -> [String: Any] {
        (call.options as? [String: Any]) ?? [:]
    }

    private func requireCode(_ call: CAPPluginCall) throws -> String {
        guard let code = OfflineJson.string(rawOptions(call), "primaryCode"),
              OfflinePaths.isWorkCode(code)
        else {
            throw OfflineError(OfflineError.invalidRequest, "Invalid primary code.")
        }
        return code
    }
}
