package com.yexca.kikoto;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URI;
import java.net.URLConnection;
import java.nio.ByteBuffer;
import java.util.function.BooleanSupplier;
import java.util.function.Consumer;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Downloads queued works one at a time and their files in order. Credentials
 * come from the stored session at run time, and every request and redirect
 * stays on the configured server's allowed routes.
 */
final class OfflineDownloader {
    enum Outcome {
        /** Nothing is left that can run now. */
        IDLE,
        /** The network failed; try again later. */
        RETRY,
        /** The scheduler stopped the run; progress is saved. */
        STOPPED,
    }

    private static final int CONNECT_TIMEOUT_MS = 15_000;
    private static final int READ_TIMEOUT_MS = 60_000;
    private static final int MAX_REDIRECTS = 3;
    private static final int MAX_ATTEMPTS = 3;
    private static final int BUFFER_BYTES = 64 * 1024;
    private static final int MAX_SMALL_BODY_BYTES = 32 * 1024 * 1024;
    private static final Pattern CONTENT_RANGE = Pattern.compile(
        "^bytes\\s+(\\d+)\\s*-\\s*(\\d+)\\s*/\\s*(\\d+|\\*)$",
        Pattern.CASE_INSENSITIVE
    );
    private static final Pattern UNSATISFIED_RANGE = Pattern.compile("^bytes\\s+\\*\\s*/\\s*(\\d+)$", Pattern.CASE_INSENSITIVE);

    private final OfflineLibrary library;

    OfflineDownloader(OfflineLibrary library) {
        this.library = library;
    }

    /**
     * Runs until nothing can download, the network fails, or {@code stopped}
     * turns true. {@code onWork} hears each work as it starts and as it moves.
     */
    Outcome run(BooleanSupplier stopped, Consumer<String> onWork) {
        while (!stopped.getAsBoolean()) {
            OfflineLibrary.Job job = library.nextJob();
            if (job == null) return Outcome.IDLE;
            onWork.accept(job.code);
            Outcome outcome;
            try {
                outcome = runJob(job, stopped, onWork);
            } finally {
                library.finishJob(job.code);
            }
            if (outcome != null) return outcome;
        }
        return Outcome.STOPPED;
    }

    /** Returns null to go on with the next work. */
    private Outcome runJob(OfflineLibrary.Job job, BooleanSupplier stopped, Consumer<String> onWork) {
        String[] credentials = library.credentialsFor(job.code);
        if (credentials == null) return null;
        KikotoAssetRequestPolicy policy;
        try {
            policy = new KikotoAssetRequestPolicy(credentials[0], credentials[1]);
        } catch (IllegalArgumentException error) {
            library.failWork(job.code, OfflineException.NEEDS_LOGIN);
            return null;
        }
        Run run = new Run(job, policy, credentials[0], stopped, onWork);
        try {
            if (job.coverSource != null) {
                try {
                    run.cover();
                } catch (FileFailure failure) {
                    // A work plays without its cover.
                    library.completeCover(job.code, null);
                }
            }
            for (OfflineLibrary.Item item : job.items) {
                run.checkContinue();
                if (!item.complete) {
                    try {
                        run.file(item);
                    } catch (FileFailure failure) {
                        library.failFile(job.code, item.treePath, failure.code);
                        continue;
                    }
                }
                if (item.parsedSource == null) continue;
                try {
                    run.parsedLyrics(item);
                } catch (FileFailure failure) {
                    // Without the server's parse the original text file still plays.
                    library.completeParsedLyrics(job.code, item.treePath, null);
                }
            }
            return null;
        } catch (WorkFailure failure) {
            library.failWork(job.code, failure.code);
            return null;
        } catch (Aborted aborted) {
            return stopped.getAsBoolean() ? Outcome.STOPPED : null;
        } catch (LocalFailure failure) {
            if (stopped.getAsBoolean()) return Outcome.STOPPED;
            // A location that went away marks its works unavailable rather than failed.
            if (!library.checkLocation(job.code) || !library.shouldContinue(job.code)) return null;
            if (failure.treePath != null) library.failFile(job.code, failure.treePath, OfflineException.IO);
            else library.failWork(job.code, OfflineException.IO);
            return null;
        } catch (IOException error) {
            if (stopped.getAsBoolean()) return Outcome.STOPPED;
            if (!library.shouldContinue(job.code)) return null;
            library.waitForNetwork(job.code);
            return Outcome.RETRY;
        }
    }

    private final class Run {
        private final OfflineLibrary.Job job;
        private final KikotoAssetRequestPolicy policy;
        private final String serverUrl;
        private final BooleanSupplier stopped;
        private final Consumer<String> onWork;
        private long lastNotifiedAt;

        Run(OfflineLibrary.Job job, KikotoAssetRequestPolicy policy, String serverUrl, BooleanSupplier stopped, Consumer<String> onWork) {
            this.job = job;
            this.policy = policy;
            this.serverUrl = serverUrl;
            this.stopped = stopped;
            this.onWork = onWork;
        }

        void checkContinue() throws Aborted {
            if (stopped.getAsBoolean() || !library.shouldContinue(job.code)) throw new Aborted();
        }

        void file(OfflineLibrary.Item item) throws IOException {
            OfflineRoot root = job.root;
            String storedParent = parentOf(item.storedPath);
            String parent = storedParent.isEmpty() ? job.code : job.code + "/" + storedParent;
            String name = nameOf(item.storedPath);
            OfflineRoot.Entry part = local(item, () -> root.createFile(parent, name + OfflinePaths.PART_SUFFIX));
            long have = Math.max(0, local(item, () -> root.length(part)));
            Long expected = item.expectedSize;
            String version = item.version;
            // Only a part whose version the server can confirm resumes; any other starts over.
            if (version == null) have = 0;
            for (int attempt = 0; attempt < MAX_ATTEMPTS; attempt++) {
                checkContinue();
                HttpURLConnection connection = open(item.source, have, have > 0 ? version : null);
                try {
                    int status = connection.getResponseCode();
                    long total;
                    if (status == HttpURLConnection.HTTP_PARTIAL && have > 0) {
                        long[] range = parseContentRange(connection.getHeaderField("Content-Range"));
                        if (range == null || range[0] != have) {
                            have = 0;
                            continue;
                        }
                        total = range[2];
                        // Another version or total means the file on the server changed: start again.
                        if (!version.equals(OfflinePaths.strongETag(connection.getHeaderField("ETag")))
                            || (total >= 0 && expected != null && total != expected)) {
                            have = 0;
                            expected = null;
                            continue;
                        }
                    } else if (status == HttpURLConnection.HTTP_OK || status == HttpURLConnection.HTTP_PARTIAL) {
                        // A full answer to a range request restarts the file from its first byte.
                        have = 0;
                        long[] range = status == HttpURLConnection.HTTP_PARTIAL
                            ? parseContentRange(connection.getHeaderField("Content-Range"))
                            : null;
                        if (status == HttpURLConnection.HTTP_PARTIAL && (range == null || range[0] != 0)) throw new FileFailure(OfflineException.HTTP);
                        total = range != null ? range[2] : connection.getContentLengthLong();
                        version = OfflinePaths.strongETag(connection.getHeaderField("ETag"));
                        // The part is emptied before the new version is recorded: a stop in between
                        // must never leave the old bytes to be resumed as the new version.
                        local(item, () -> {
                            root.openWrite(part, 0).close();
                            return null;
                        });
                    } else if (status == 416 && have > 0) {
                        // The server answers 416 only when If-Range matched, so the part is that whole version.
                        long whole = unsatisfiedTotal(connection.getHeaderField("Content-Range"));
                        if (whole == have && (expected == null || expected == have)) {
                            finish(item, part, parent, name, have);
                            return;
                        }
                        have = 0;
                        expected = null;
                        continue;
                    } else if (status == HttpURLConnection.HTTP_UNAUTHORIZED) {
                        throw new WorkFailure(OfflineException.NEEDS_LOGIN);
                    } else {
                        throw new FileFailure(OfflineException.HTTP);
                    }
                    expected = total >= 0 ? total : null;
                    library.recordRemoteFile(job.code, item.treePath, expected, version);
                    if (total >= 0) requireSpace(total - have);
                    long written = copy(item, connection, part, have);
                    if (total >= 0 && written != total) {
                        if (written < total) throw new IOException("The download ended early.");
                        library.progress(job.code, item.treePath, 0);
                        local(item, () -> {
                            root.openWrite(part, 0).close();
                            return null;
                        });
                        throw new FileFailure(OfflineException.SIZE_MISMATCH);
                    }
                    finish(item, part, parent, name, written);
                    return;
                } finally {
                    connection.disconnect();
                }
            }
            throw new FileFailure(OfflineException.HTTP);
        }

        private void finish(OfflineLibrary.Item item, OfflineRoot.Entry part, String parent, String name, long size) throws IOException {
            OfflineRoot root = job.root;
            OfflineRoot.Entry stored = local(item, () -> {
                // A file left under the final name by an earlier attempt would make the provider pick another name.
                OfflineRoot.Entry stale = root.find(parent, name);
                if (stale != null) root.delete(stale);
                return root.rename(part, name);
            });
            library.completeFile(job.code, item.treePath, stored, size);
            onWork.accept(job.code);
        }

        private long copy(OfflineLibrary.Item item, HttpURLConnection connection, OfflineRoot.Entry part, long offset) throws IOException {
            OfflineRoot root = job.root;
            long written = offset;
            try (
                InputStream input = connection.getInputStream();
                OfflineRoot.Handle handle = local(item, () -> root.openWrite(part, offset))
            ) {
                byte[] buffer = new byte[BUFFER_BYTES];
                while (true) {
                    checkContinue();
                    int count = input.read(buffer);
                    if (count < 0) break;
                    if (count == 0) continue;
                    ByteBuffer chunk = ByteBuffer.wrap(buffer, 0, count);
                    local(item, () -> {
                        while (chunk.hasRemaining()) handle.channel.write(chunk);
                        return null;
                    });
                    written += count;
                    library.progress(job.code, item.treePath, written);
                    notifyMoved();
                }
                local(item, () -> {
                    handle.channel.force(false);
                    return null;
                });
            } catch (IOException error) {
                library.progress(job.code, item.treePath, written);
                throw error;
            }
            return written;
        }

        void parsedLyrics(OfflineLibrary.Item item) throws IOException {
            byte[] body = fetchSmall(item.parsedSource);
            if (body == null) {
                library.completeParsedLyrics(job.code, item.treePath, null);
                return;
            }
            OfflineRoot.Entry stored = writeSmall(item, job.code + "/" + parentOf(item.parsedPath), nameOf(item.parsedPath), body);
            library.completeParsedLyrics(job.code, item.treePath, stored);
        }

        void cover() throws IOException {
            String[] contentType = new String[1];
            byte[] body = fetchSmall(job.coverSource, contentType);
            if (body == null) {
                library.completeCover(job.code, null);
                return;
            }
            String name = "cover." + OfflinePaths.coverExtension(contentType[0], job.coverSource);
            OfflineRoot.Entry stored = writeSmall(null, job.code, name, body);
            library.completeCover(job.code, stored);
        }

        private byte[] fetchSmall(String route, String... contentType) throws IOException {
            checkContinue();
            HttpURLConnection connection = open(route, 0, null);
            try {
                int status = connection.getResponseCode();
                if (status == HttpURLConnection.HTTP_UNAUTHORIZED) throw new WorkFailure(OfflineException.NEEDS_LOGIN);
                if (status != HttpURLConnection.HTTP_OK) return null;
                if (contentType.length > 0) contentType[0] = connection.getContentType();
                try (InputStream input = connection.getInputStream()) {
                    ByteArrayOutputStream output = new ByteArrayOutputStream();
                    byte[] buffer = new byte[16 * 1024];
                    int count;
                    while ((count = input.read(buffer)) >= 0) {
                        checkContinue();
                        if (output.size() + count > MAX_SMALL_BODY_BYTES) return null;
                        output.write(buffer, 0, count);
                    }
                    return output.toByteArray();
                }
            } finally {
                connection.disconnect();
            }
        }

        private OfflineRoot.Entry writeSmall(OfflineLibrary.Item item, String parent, String name, byte[] body) throws IOException {
            OfflineRoot root = job.root;
            requireSpace(body.length);
            return local(item, () -> {
                OfflineRoot.Entry stalePart = root.find(parent, name + OfflinePaths.PART_SUFFIX);
                if (stalePart != null) root.delete(stalePart);
                OfflineRoot.Entry part = root.createFile(parent, name + OfflinePaths.PART_SUFFIX);
                try (OfflineRoot.Handle handle = root.openWrite(part, 0)) {
                    ByteBuffer buffer = ByteBuffer.wrap(body);
                    while (buffer.hasRemaining()) handle.channel.write(buffer);
                    handle.channel.force(false);
                }
                OfflineRoot.Entry stale = root.find(parent, name);
                if (stale != null) root.delete(stale);
                return root.rename(part, name);
            });
        }

        private void requireSpace(long bytes) throws WorkFailure {
            Long free = job.root.freeBytes();
            if (free != null && bytes > 0 && bytes + OfflineLibrary.SPACE_MARGIN_BYTES > free) {
                throw new WorkFailure(OfflineException.INSUFFICIENT_SPACE);
            }
        }

        /**
         * Opens a route; a positive {@code rangeStart} asks for the rest of the
         * file only while it is still {@code version}, else for the whole file.
         */
        private HttpURLConnection open(String route, long rangeStart, String version) throws IOException {
            URI current;
            try {
                current = URI.create(OfflinePaths.serverUrl(serverUrl, route));
            } catch (IllegalArgumentException error) {
                throw new FileFailure(OfflineException.INVALID_REQUEST);
            }
            if (!policy.allows(current, "GET") || !isDownloadRoute(current)) throw new FileFailure(OfflineException.INVALID_REQUEST);
            for (int redirects = 0; ; redirects++) {
                URLConnection raw = current.toURL().openConnection();
                if (!(raw instanceof HttpURLConnection)) throw new FileFailure(OfflineException.INVALID_REQUEST);
                HttpURLConnection connection = (HttpURLConnection) raw;
                connection.setConnectTimeout(CONNECT_TIMEOUT_MS);
                connection.setReadTimeout(READ_TIMEOUT_MS);
                connection.setInstanceFollowRedirects(false);
                connection.setRequestMethod("GET");
                connection.setRequestProperty("Accept-Encoding", "identity");
                connection.setRequestProperty("X-Kikoto-Mobile", "1");
                String authorization = policy.authorizationHeader();
                if (!authorization.isEmpty()) connection.setRequestProperty("Authorization", authorization);
                if (rangeStart > 0 && version != null) {
                    connection.setRequestProperty("Range", "bytes=" + rangeStart + "-");
                    connection.setRequestProperty("If-Range", version);
                }
                library.attachConnection(job.code, connection);
                int status;
                try {
                    status = connection.getResponseCode();
                } catch (IOException error) {
                    connection.disconnect();
                    checkContinue();
                    throw error;
                }
                if (!isRedirect(status)) return connection;
                String location = connection.getHeaderField("Location");
                connection.disconnect();
                URI next = policy.resolveRedirect(current, location, "GET");
                if (next == null || redirects >= MAX_REDIRECTS || !isDownloadRoute(next)) throw new FileFailure(OfflineException.HTTP);
                current = next;
            }
        }

        /** Whether a URL on the configured server is one of the three routes a download may request. */
        private boolean isDownloadRoute(URI uri) {
            String base;
            try {
                base = new URI(serverUrl.trim()).getRawPath();
            } catch (java.net.URISyntaxException error) {
                return false;
            }
            base = base == null ? "" : base;
            while (base.endsWith("/")) base = base.substring(0, base.length() - 1);
            String path = uri.getRawPath();
            if (path == null || !path.startsWith(base + "/")) return false;
            String route = path.substring(base.length()) + (uri.getRawQuery() == null ? "" : "?" + uri.getRawQuery());
            return OfflinePaths.isDownloadSource(route) || OfflinePaths.isLyricsSource(route) || OfflinePaths.isCoverSource(route);
        }

        private void notifyMoved() {
            long now = System.currentTimeMillis();
            if (now - lastNotifiedAt < 1_000L) return;
            lastNotifiedAt = now;
            onWork.accept(job.code);
        }
    }

    static long[] parseContentRange(String value) {
        if (value == null) return null;
        Matcher match = CONTENT_RANGE.matcher(value.trim());
        if (!match.matches()) return null;
        try {
            long start = Long.parseLong(match.group(1));
            long end = Long.parseLong(match.group(2));
            long total = "*".equals(match.group(3)) ? -1 : Long.parseLong(match.group(3));
            if (start > end || (total >= 0 && end >= total)) return null;
            return new long[] {start, end, total};
        } catch (NumberFormatException error) {
            return null;
        }
    }

    private static long unsatisfiedTotal(String value) {
        if (value == null) return -1;
        Matcher match = UNSATISFIED_RANGE.matcher(value.trim());
        if (!match.matches()) return -1;
        try {
            return Long.parseLong(match.group(1));
        } catch (NumberFormatException error) {
            return -1;
        }
    }

    private static boolean isRedirect(int status) {
        return status == 301 || status == 302 || status == 303 || status == 307 || status == 308;
    }

    private static String parentOf(String path) {
        int slash = path.lastIndexOf('/');
        return slash < 0 ? "" : path.substring(0, slash);
    }

    private static String nameOf(String path) {
        return path.substring(path.lastIndexOf('/') + 1);
    }

    private interface LocalAction<T> {
        T run() throws IOException;
    }

    /** Runs a storage step, so a storage failure is not mistaken for a network one. */
    private static <T> T local(OfflineLibrary.Item item, LocalAction<T> action) throws LocalFailure {
        try {
            return action.run();
        } catch (LocalFailure failure) {
            throw failure;
        } catch (IOException | RuntimeException error) {
            throw new LocalFailure(item == null ? null : item.treePath, error);
        }
    }

    /** One file failed for good; the work goes on with its other files. */
    private static final class FileFailure extends IOException {
        final String code;

        FileFailure(String code) {
            super(code);
            this.code = code;
        }
    }

    /** The whole work stops until the user resumes it. */
    private static final class WorkFailure extends IOException {
        final String code;

        WorkFailure(String code) {
            super(code);
            this.code = code;
        }
    }

    /** The run was paused, removed, handed to another account, or stopped by the scheduler. */
    private static final class Aborted extends IOException {
        Aborted() {
            super("Download stopped.");
        }
    }

    private static final class LocalFailure extends IOException {
        final String treePath;

        LocalFailure(String treePath, Throwable cause) {
            super(cause);
            this.treePath = treePath;
        }
    }
}
