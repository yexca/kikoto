package com.yexca.kikoto;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.URI;
import java.net.URISyntaxException;
import java.nio.ByteBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.CodingErrorAction;
import java.nio.charset.StandardCharsets;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.Locale;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Serves downloaded files to the WebView at {@code <origin>/_kikoto_offline/}.
 * A URL is decoded and looked up exactly in the work's manifest; it is never
 * joined into a file system path. Anything else is a 404.
 */
final class OfflineUrlServer {
    static final String PREFIX = "/_kikoto_offline/";
    private static final Pattern SINGLE_RANGE = Pattern.compile("^bytes\\s*=\\s*(\\d*)\\s*-\\s*(\\d*)\\s*$", Pattern.CASE_INSENSITIVE);

    private OfflineUrlServer() {}

    /** Whether a URL path belongs to the offline routes; the caller checks the origin. */
    static boolean isOfflinePath(String rawPath) {
        return rawPath != null && rawPath.startsWith(PREFIX);
    }

    /** Whether a URL is an offline route on the given page origin, the WebView's local origin. */
    static boolean isOfflineUrl(String url, String origin) {
        try {
            URI uri = new URI(url);
            URI base = new URI(origin);
            return uri.getScheme() != null &&
                uri.getScheme().equalsIgnoreCase(base.getScheme()) &&
                uri.getHost() != null &&
                uri.getHost().equalsIgnoreCase(base.getHost()) &&
                uri.getPort() == base.getPort() &&
                isOfflinePath(uri.getRawPath());
        } catch (URISyntaxException error) {
            return false;
        }
    }

    static Response serve(OfflineLibrary library, String url, String method, Map<String, String> requestHeaders) {
        String normalizedMethod = method == null ? "" : method.toUpperCase(Locale.ROOT);
        Target target = parse(url);
        if (target == null) return notFound();
        if (!"GET".equals(normalizedMethod) && !"HEAD".equals(normalizedMethod)) {
            Map<String, String> headers = new LinkedHashMap<>();
            headers.put("Allow", "GET, HEAD");
            return new Response(405, "Method Not Allowed", "text/plain", "UTF-8", headers, new ByteArrayInputStream(new byte[0]));
        }
        OfflineLibrary.Served served;
        String mimeType;
        String encoding = null;
        switch (target.kind) {
            case "file":
                served = library.file(target.code, target.treePath);
                mimeType = served == null ? null : OfflinePaths.mimeType(served.name);
                break;
            case "lyrics":
                served = library.lyrics(target.code, target.treePath);
                mimeType = "application/json";
                encoding = "UTF-8";
                break;
            default:
                served = library.cover(target.code);
                mimeType = served == null ? null : OfflinePaths.mimeType(served.name);
                break;
        }
        if (served == null) return notFound();
        OfflineRoot.Handle handle;
        long size;
        try {
            handle = served.root.openRead(served.entry);
            size = handle.channel.size();
        } catch (IOException | RuntimeException error) {
            return notFound();
        }
        Map<String, String> headers = new LinkedHashMap<>();
        headers.put("Accept-Ranges", "bytes");
        headers.put("Cache-Control", "no-store");
        headers.put("Content-Type", encoding == null ? mimeType : mimeType + "; charset=" + encoding.toLowerCase(Locale.ROOT));
        long[] range = requestedRange(header(requestHeaders, "range"), size);
        if (range != null && range.length == 0) {
            closeQuietly(handle);
            headers.put("Content-Range", "bytes */" + size);
            headers.put("Content-Length", "0");
            return new Response(416, "Range Not Satisfiable", mimeType, encoding, headers, new ByteArrayInputStream(new byte[0]));
        }
        int status = range == null ? 200 : 206;
        long start = range == null ? 0 : range[0];
        long end = range == null ? size - 1 : range[1];
        headers.put("Content-Length", Long.toString(Math.max(0, end - start + 1)));
        if (range != null) headers.put("Content-Range", "bytes " + start + "-" + end + "/" + size);
        InputStream body;
        if ("HEAD".equals(normalizedMethod)) {
            closeQuietly(handle);
            body = new ByteArrayInputStream(new byte[0]);
        } else {
            body = new FileStream(handle, size, end + 1);
        }
        return new Response(status, status == 200 ? "OK" : "Partial Content", mimeType, encoding, headers, body);
    }

    /** Reads a whole offline resource, such as the notification's cover, or returns null. */
    static byte[] read(OfflineLibrary library, String url, int maxBytes) {
        Response response = serve(library, url, "GET", Collections.emptyMap());
        try (InputStream body = response.body) {
            if (response.status != 200) return null;
            ByteArrayOutputStream output = new ByteArrayOutputStream();
            byte[] buffer = new byte[16 * 1024];
            int count;
            while ((count = body.read(buffer)) >= 0) {
                if (output.size() + count > maxBytes) return null;
                output.write(buffer, 0, count);
            }
            return output.toByteArray();
        } catch (IOException error) {
            return null;
        }
    }

    static final class Target {
        final String code;
        final String kind;
        final String treePath;

        Target(String code, String kind, String treePath) {
            this.code = code;
            this.kind = kind;
            this.treePath = treePath;
        }
    }

    /** The work, kind, and tree path a URL names, or null when it does not follow the route table. */
    static Target parse(String url) {
        String rawPath;
        try {
            URI uri = new URI(url);
            rawPath = uri.getRawPath();
            if (uri.getRawFragment() != null) return null;
        } catch (URISyntaxException error) {
            return null;
        }
        if (!isOfflinePath(rawPath)) return null;
        String[] rawSegments = rawPath.substring(PREFIX.length()).split("/", -1);
        if (rawSegments.length < 2) return null;
        String code = decodeSegment(rawSegments[0]);
        String kind = rawSegments[1];
        if (!OfflinePaths.isWorkCode(code)) return null;
        if ("cover".equals(kind)) return rawSegments.length == 2 ? new Target(code, kind, null) : null;
        if (!"file".equals(kind) && !"lyrics".equals(kind)) return null;
        if (rawSegments.length < 3) return null;
        StringBuilder treePath = new StringBuilder();
        for (int index = 2; index < rawSegments.length; index++) {
            String segment = decodeSegment(rawSegments[index]);
            if (segment == null || segment.isEmpty() || ".".equals(segment) || "..".equals(segment) || segment.indexOf('/') >= 0) {
                return null;
            }
            if (index > 2) treePath.append('/');
            treePath.append(segment);
        }
        return OfflinePaths.isTreePath(treePath.toString()) ? new Target(code, kind, treePath.toString()) : null;
    }

    /** Percent-decodes one segment as {@code encodeURIComponent} wrote it; a plus sign stays a plus sign. */
    static String decodeSegment(String raw) {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(raw.length());
        for (int index = 0; index < raw.length(); index++) {
            char value = raw.charAt(index);
            if (value == '%') {
                if (index + 2 >= raw.length()) return null;
                int high = Character.digit(raw.charAt(index + 1), 16);
                int low = Character.digit(raw.charAt(index + 2), 16);
                if (high < 0 || low < 0) return null;
                bytes.write(high * 16 + low);
                index += 2;
            } else if (value < 0x80) {
                bytes.write(value);
            } else {
                byte[] encoded = String.valueOf(value).getBytes(StandardCharsets.UTF_8);
                if (Character.isHighSurrogate(value) && index + 1 < raw.length()) {
                    encoded = raw.substring(index, index + 2).getBytes(StandardCharsets.UTF_8);
                    index++;
                }
                bytes.write(encoded, 0, encoded.length);
            }
        }
        try {
            return StandardCharsets.UTF_8.newDecoder()
                .onMalformedInput(CodingErrorAction.REPORT)
                .onUnmappableCharacter(CodingErrorAction.REPORT)
                .decode(ByteBuffer.wrap(bytes.toByteArray()))
                .toString();
        } catch (CharacterCodingException error) {
            return null;
        }
    }

    /**
     * The inclusive byte range a request asks for: null for the whole file
     * (no header, several ranges, or a header this server does not read), and
     * an empty array when the range lies outside the file.
     */
    static long[] requestedRange(String header, long size) {
        if (header == null) return null;
        Matcher match = SINGLE_RANGE.matcher(header.trim());
        if (!match.matches()) return null;
        String first = match.group(1);
        String last = match.group(2);
        try {
            if (first.isEmpty()) {
                if (last.isEmpty()) return null;
                long suffix = Long.parseLong(last);
                if (suffix == 0 || size == 0) return new long[0];
                return new long[] {Math.max(0, size - suffix), size - 1};
            }
            long start = Long.parseLong(first);
            if (start >= size) return new long[0];
            long end = last.isEmpty() ? size - 1 : Math.min(Long.parseLong(last), size - 1);
            if (end < start) return null;
            return new long[] {start, end};
        } catch (NumberFormatException error) {
            return null;
        }
    }

    private static String header(Map<String, String> headers, String name) {
        if (headers == null) return null;
        for (Map.Entry<String, String> entry : headers.entrySet()) {
            if (entry.getKey() != null && name.equalsIgnoreCase(entry.getKey())) return entry.getValue();
        }
        return null;
    }

    private static Response notFound() {
        return new Response(404, "Not Found", "text/plain", "UTF-8", Collections.emptyMap(), new ByteArrayInputStream(new byte[0]));
    }

    private static void closeQuietly(OfflineRoot.Handle handle) {
        try {
            handle.close();
        } catch (IOException ignored) {
            // Nothing was read from it.
        }
    }

    static final class Response {
        final int status;
        final String reason;
        final String mimeType;
        final String encoding;
        final Map<String, String> headers;
        final InputStream body;

        Response(int status, String reason, String mimeType, String encoding, Map<String, String> headers, InputStream body) {
            this.status = status;
            this.reason = reason;
            this.mimeType = mimeType;
            this.encoding = encoding;
            this.headers = Collections.unmodifiableMap(new LinkedHashMap<>(headers));
            this.body = body;
        }
    }

    /**
     * A local file as Chromium's stream loader expects it: the stream starts
     * at byte 0, Chromium skips to a requested range itself (a skip only moves
     * the read position), {@link #available()} reports the file's length, and
     * reading stops after the range's last byte.
     */
    static final class FileStream extends InputStream {
        private final OfflineRoot.Handle handle;
        private final long size;
        private final long limit;
        private long position;

        FileStream(OfflineRoot.Handle handle, long size, long limit) {
            this.handle = handle;
            this.size = size;
            this.limit = Math.min(size, limit);
        }

        @Override
        public int available() {
            return size >= Integer.MAX_VALUE ? Integer.MAX_VALUE : (int) size;
        }

        @Override
        public int read() throws IOException {
            byte[] one = new byte[1];
            int count = read(one, 0, 1);
            return count <= 0 ? -1 : one[0] & 0xff;
        }

        @Override
        public int read(byte[] buffer, int offset, int length) throws IOException {
            if (length == 0) return 0;
            if (position >= limit) return -1;
            int requested = (int) Math.min(length, limit - position);
            int count = handle.channel.read(ByteBuffer.wrap(buffer, offset, requested), position);
            if (count <= 0) return -1;
            position += count;
            return count;
        }

        @Override
        public long skip(long count) {
            if (count <= 0) return 0;
            long next = Math.min(size, position + count);
            long skipped = next - position;
            position = next;
            return skipped;
        }

        @Override
        public void close() throws IOException {
            handle.close();
        }
    }
}
