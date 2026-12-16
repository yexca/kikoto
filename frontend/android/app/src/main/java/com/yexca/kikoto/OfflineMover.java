package com.yexca.kikoto;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.function.BooleanSupplier;
import java.util.function.Consumer;

/**
 * Moves downloaded works between locations, one at a time, without losing
 * data: every file is copied into the target and its length checked, the
 * target's manifest is written and the index switched to it, and only then is
 * the source deleted. Until the switch the source stays the live copy, so a
 * failure, a cancel, or a stop deletes the partial target copy and nothing
 * else.
 */
final class OfflineMover {
    enum Outcome {
        /** Nothing is left that can move now. */
        IDLE,
        /** The scheduler stopped the run; the move waits for the next one. */
        STOPPED,
    }

    private static final int BUFFER_BYTES = 256 * 1024;

    private final OfflineLibrary library;

    OfflineMover(OfflineLibrary library) {
        this.library = library;
    }

    /** Runs until nothing can move or {@code stopped} turns true; {@code onWork} hears each work as it moves. */
    Outcome run(BooleanSupplier stopped, Consumer<String> onWork) {
        while (!stopped.getAsBoolean()) {
            OfflineLibrary.MoveJob job = library.nextMove();
            if (job == null) return Outcome.IDLE;
            onWork.accept(job.code);
            new Run(job, stopped, onWork).move();
        }
        return Outcome.STOPPED;
    }

    /** One file of the work folder to copy, as its path below the work folder. */
    private static final class Piece {
        final OfflineRoot.Entry source;
        /** The path the manifest names it by, or null for a file the manifest does not list. */
        final String manifestPath;
        final String relativePath;
        long length;

        Piece(OfflineRoot.Entry source, String manifestPath, String relativePath) {
            this.source = source;
            this.manifestPath = manifestPath;
            this.relativePath = relativePath;
        }
    }

    private final class Run {
        private final OfflineLibrary.MoveJob job;
        private final BooleanSupplier stopped;
        private final Consumer<String> onWork;
        private long lastNotifiedAt;

        Run(OfflineLibrary.MoveJob job, BooleanSupplier stopped, Consumer<String> onWork) {
            this.job = job;
            this.stopped = stopped;
            this.onWork = onWork;
        }

        void move() {
            String code = job.code;
            boolean switched;
            try {
                // A copy left by an earlier attempt of this move is its own.
                if (job.resumed) job.target.delete(folder());
                List<Piece> pieces = pieces();
                long total = 0;
                for (Piece piece : pieces) total += piece.length;
                Long free = job.target.freeBytes();
                if (free != null && total + OfflineLibrary.SPACE_MARGIN_BYTES > free) {
                    throw new Failure(OfflineException.INSUFFICIENT_SPACE);
                }
                library.moveStarted(code, total);
                Map<String, OfflineRoot.Entry> copied = new HashMap<>();
                long done = 0;
                for (Piece piece : pieces) {
                    checkContinue();
                    OfflineRoot.Entry stored = copy(piece, done);
                    // The copy counts only once its length matches the source's.
                    if (job.target.length(stored) != piece.length) throw new Failure(OfflineException.SIZE_MISMATCH);
                    if (piece.manifestPath != null) copied.put(piece.manifestPath, stored);
                    done += piece.length;
                    library.moveProgress(code, done);
                }
                checkContinue();
                switched = library.switchMove(code, copied);
                if (!switched) {
                    if (library.moveShouldContinue(code)) throw new Failure(OfflineException.IO);
                    throw new Aborted();
                }
            } catch (Aborted aborted) {
                library.endMove(code, null, rollBack());
                return;
            } catch (Failure failure) {
                library.endMove(code, failure.code, rollBack());
                return;
            } catch (IOException | RuntimeException error) {
                boolean rolledBack = rollBack();
                String reason = library.moveLocationsAvailable(code) ? OfflineException.IO : OfflineException.LOCATION_UNAVAILABLE;
                library.endMove(code, stopped.getAsBoolean() ? null : reason, rolledBack);
                return;
            }
            // The target is live now; the old copy goes, or waits for the next start.
            boolean sourceDeleted;
            try {
                // Only what the app wrote goes; anything else in the source folder stays there.
                OfflineLibrary.deleteWorkFiles(job.source, code, job.manifest, true);
                sourceDeleted = true;
            } catch (IOException | RuntimeException error) {
                sourceDeleted = false;
            }
            library.finishSwitchedMove(code, sourceDeleted);
            onWork.accept(code);
        }

        private OfflineRoot.Entry folder() {
            return new OfflineRoot.Entry(job.code, null);
        }

        /** Every file of the work folder the move carries, with its length now. */
        private List<Piece> pieces() throws IOException {
            List<Piece> result = new ArrayList<>();
            OfflineManifest manifest = job.manifest;
            for (OfflineManifest.FileEntry file : manifest.files) {
                if (file.complete()) {
                    add(result, job.source.entry(job.code + "/" + file.storedPath, file.documentUri), file.storedPath, file.storedPath);
                } else {
                    // A partial download moves with the work, so it resumes where it stopped.
                    String parent = parentOf(file.storedPath);
                    OfflineRoot.Entry part = job.source.find(
                        parent.isEmpty() ? job.code : job.code + "/" + parent,
                        nameOf(file.storedPath) + OfflinePaths.PART_SUFFIX
                    );
                    if (part != null) add(result, part, null, file.storedPath + OfflinePaths.PART_SUFFIX);
                }
                if (file.parsedLyrics != null) {
                    add(result, job.source.entry(job.code + "/" + file.parsedLyrics, file.parsedLyricsUri), file.parsedLyrics, file.parsedLyrics);
                }
            }
            if (manifest.cover != null) {
                add(result, job.source.entry(job.code + "/" + manifest.cover, manifest.coverUri), manifest.cover, manifest.cover);
            }
            return result;
        }

        private void add(List<Piece> result, OfflineRoot.Entry source, String manifestPath, String relativePath) throws IOException {
            long length = job.source.length(source);
            if (length < 0) {
                // A file the manifest calls complete must be there; a lost parsed lyrics file or cover is only dropped.
                if (manifestPath != null && isCompleteFile(manifestPath)) throw new Failure(OfflineException.IO);
                return;
            }
            Piece piece = new Piece(source, manifestPath, relativePath);
            piece.length = length;
            result.add(piece);
        }

        private boolean isCompleteFile(String manifestPath) {
            for (OfflineManifest.FileEntry file : job.manifest.files) {
                if (file.complete() && file.storedPath.equals(manifestPath)) return true;
            }
            return false;
        }

        private OfflineRoot.Entry copy(Piece piece, long before) throws IOException {
            String parent = parentOf(piece.relativePath);
            OfflineRoot.Entry stored = job.target.createFile(
                parent.isEmpty() ? job.code : job.code + "/" + parent,
                nameOf(piece.relativePath)
            );
            try (
                OfflineRoot.Handle input = job.source.openRead(piece.source);
                OfflineRoot.Handle output = job.target.openWrite(stored, 0)
            ) {
                ByteBuffer buffer = ByteBuffer.allocate(BUFFER_BYTES);
                long written = 0;
                while (true) {
                    checkContinue();
                    buffer.clear();
                    int count = input.channel.read(buffer);
                    if (count < 0) break;
                    if (count == 0) continue;
                    buffer.flip();
                    while (buffer.hasRemaining()) output.channel.write(buffer);
                    written += count;
                    library.moveProgress(job.code, before + written);
                    notifyMoved();
                }
                output.channel.force(false);
            }
            return stored;
        }

        /** Deletes the partial copy in the target; the source is never touched before the switch. */
        private boolean rollBack() {
            try {
                job.target.delete(folder());
                return true;
            } catch (IOException | RuntimeException error) {
                return false;
            }
        }

        private void checkContinue() throws Aborted {
            if (stopped.getAsBoolean()) {
                library.stopActiveMove();
                throw new Aborted();
            }
            if (!library.moveShouldContinue(job.code)) throw new Aborted();
        }

        private void notifyMoved() {
            long now = System.currentTimeMillis();
            if (now - lastNotifiedAt < 1_000L) return;
            lastNotifiedAt = now;
            onWork.accept(job.code);
        }
    }

    private static String parentOf(String path) {
        int slash = path.lastIndexOf('/');
        return slash < 0 ? "" : path.substring(0, slash);
    }

    private static String nameOf(String path) {
        return path.substring(path.lastIndexOf('/') + 1);
    }

    /** The move stops with a contract error code; the work stays where it was. */
    private static final class Failure extends IOException {
        final String code;

        Failure(String code) {
            super(code);
            this.code = code;
        }
    }

    /** Cancelled by the user, or stopped by the scheduler. */
    private static final class Aborted extends IOException {
        Aborted() {
            super("Move stopped.");
        }
    }
}
