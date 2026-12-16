import Foundation

/// Moves downloaded works between locations one at a time without losing data:
/// copies every file and verifies its size, writes the target manifest and
/// switches the index, and deletes the source only after the switch.
final class OfflineMover {
    enum Outcome {
        case idle
        case stopped
    }

    private static let bufferBytes = 256 * 1024

    private struct Piece {
        let sourcePath: String
        let manifestPath: String?
        let relativePath: String
        let length: Int64
    }

    private enum MoveError: Error {
        case failure(String)
        case aborted
    }

    private let library: OfflineLibrary

    init(library: OfflineLibrary) {
        self.library = library
    }

    func run(stopped: @escaping () -> Bool) -> Outcome {
        while !stopped() {
            guard let job = library.nextMove() else { return .idle }
            runMove(job, stopped: stopped)
        }
        return .stopped
    }

    private func runMove(_ job: OfflineLibrary.MoveJob, stopped: @escaping () -> Bool) {
        let code = job.code

        func rollBack() -> Bool {
            do {
                try job.target.delete(code)
                return true
            } catch {
                return false
            }
        }

        func checkContinue() throws {
            if stopped() {
                library.stopActiveMove()
                throw MoveError.aborted
            }
            if !library.moveShouldContinue(code) {
                throw MoveError.aborted
            }
        }

        do {
            if job.resumed {
                try job.target.delete(code)
            }
            let pieces = try collectPieces(job)
            let total = pieces.reduce(Int64(0)) { $0 + $1.length }
            if let free = job.target.freeBytes(), total + OfflineLibrary.spaceMarginBytes > free {
                throw MoveError.failure(OfflineError.insufficientSpace)
            }
            library.moveStarted(code, totalBytes: total)

            var copied: [String: String] = [:]
            var done: Int64 = 0
            for piece in pieces {
                try checkContinue()
                let stored = try copyPiece(job: job, piece: piece, before: done, checkContinue: checkContinue)
                if try job.target.length(stored) != piece.length {
                    throw MoveError.failure(OfflineError.sizeMismatch)
                }
                if let manifestPath = piece.manifestPath {
                    copied[manifestPath] = stored
                }
                done += piece.length
                library.moveProgress(code, copiedBytes: done)
            }
            try checkContinue()
            let switched = library.switchMove(code: code, copied: copied)
            if !switched {
                if library.moveShouldContinue(code) {
                    throw MoveError.failure(OfflineError.io)
                }
                throw MoveError.aborted
            }
        } catch MoveError.aborted {
            library.endMove(code: code, error: nil, rolledBack: rollBack())
            return
        } catch let MoveError.failure(errorCode) {
            library.endMove(code: code, error: errorCode, rolledBack: rollBack())
            return
        } catch {
            let rolledBack = rollBack()
            let reason = library.moveLocationsAvailable(code) ? OfflineError.io : OfflineError.locationUnavailable
            library.endMove(code: code, error: stopped() ? nil : reason, rolledBack: rolledBack)
            return
        }

        // The target is live now; delete the old copy, or leave it for next startup recovery.
        let sourceDeleted: Bool
        do {
            // Only what the app wrote goes; anything else in the source folder stays there.
            try OfflineLibrary.deleteWorkFiles(root: job.source, code: code, manifest: job.manifest)
            sourceDeleted = true
        } catch {
            sourceDeleted = false
        }
        library.finishSwitchedMove(code: code, sourceDeleted: sourceDeleted)
    }

    private func collectPieces(_ job: OfflineLibrary.MoveJob) throws -> [Piece] {
        var result: [Piece] = []
        let manifest = job.manifest

        func add(sourcePath: String, manifestPath: String?, relativePath: String) throws {
            let length = try job.source.length(sourcePath)
            if length < 0 {
                if let manifestPath, manifest.files.contains(where: { $0.isComplete && $0.storedPath == manifestPath }) {
                    throw MoveError.failure(OfflineError.io)
                }
                return
            }
            result.append(Piece(sourcePath: sourcePath, manifestPath: manifestPath, relativePath: relativePath, length: length))
        }

        for file in manifest.files {
            if file.isComplete {
                try add(sourcePath: "\(job.code)/\(file.storedPath)", manifestPath: file.storedPath, relativePath: file.storedPath)
            } else {
                let parent = OfflinePaths.parentOf(file.storedPath)
                let dir = parent.isEmpty ? job.code : "\(job.code)/\(parent)"
                let partName = OfflinePaths.nameOf(file.storedPath) + OfflinePaths.partSuffix
                if let part = try job.source.find(parent: dir, name: partName) {
                    try add(sourcePath: part, manifestPath: nil, relativePath: file.storedPath + OfflinePaths.partSuffix)
                }
            }
            if let parsed = file.parsedLyrics {
                try add(sourcePath: "\(job.code)/\(parsed)", manifestPath: parsed, relativePath: parsed)
            }
        }
        if let cover = manifest.cover {
            try add(sourcePath: "\(job.code)/\(cover)", manifestPath: cover, relativePath: cover)
        }
        return result
    }

    private func copyPiece(
        job: OfflineLibrary.MoveJob,
        piece: Piece,
        before: Int64,
        checkContinue: () throws -> Void
    ) throws -> String {
        let parent = OfflinePaths.parentOf(piece.relativePath)
        let dir = parent.isEmpty ? job.code : "\(job.code)/\(parent)"
        let name = OfflinePaths.nameOf(piece.relativePath)
        let stored = try job.target.createFile(parent: dir, name: name)
        let reader = try job.source.openReadHandle(piece.sourcePath)
        defer { reader.close() }
        let writer = try job.target.openWriteHandle(stored, offset: 0)
        defer { writer.close() }

        var written: Int64 = 0
        while true {
            try checkContinue()
            let chunk = try reader.fileHandle.read(upToCount: Self.bufferBytes) ?? Data()
            if chunk.isEmpty { break }
            try writer.write(chunk)
            written += Int64(chunk.count)
            library.moveProgress(job.code, copiedBytes: before + written)
        }
        try writer.synchronize()
        return stored
    }
}
