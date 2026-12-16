package com.yexca.kikoto;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.Collection;
import java.util.HashSet;
import java.util.Locale;
import java.util.Set;
import java.util.regex.Pattern;

/** Names, paths, and server routes of offline downloads. */
final class OfflinePaths {
    static final String MANIFEST = "manifest.json";
    static final String PART_SUFFIX = ".part";
    static final String PRIVATE_DIR = ".kikoto";
    static final String NO_MEDIA = ".nomedia";

    // A file name leaves room for the ".part" suffix within FAT's 255 bytes.
    static final int MAX_NAME_BYTES = 255 - PART_SUFFIX.length();
    private static final int HASH_CHARS = 8;
    private static final int MAX_KEPT_EXTENSION_BYTES = 16;

    private static final Pattern WORK_CODE = Pattern.compile("^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$");
    private static final Pattern DOWNLOAD_SOURCE = Pattern.compile("^/api/media/[1-9][0-9]{0,18}/download$");
    private static final Pattern LYRICS_SOURCE = Pattern.compile("^/api/media/[1-9][0-9]{0,18}/text\\?format=lyrics$");
    private static final Pattern COVER_SOURCE = Pattern.compile("^/api/assets/covers/[^?#\\\\]+(?:\\?[^#\\\\]*)?$");
    private static final Pattern STRONG_ETAG = Pattern.compile("^\"[\\x21\\x23-\\x7E]{1,128}\"$");
    private static final Pattern RESERVED_ROOT_NAME = Pattern.compile(
        "^(?:manifest\\.json(?:\\.tmp)?|cover\\..*|\\.kikoto)$",
        Pattern.CASE_INSENSITIVE
    );

    private OfflinePaths() {}

    static boolean isWorkCode(String value) {
        return value != null && WORK_CODE.matcher(value).matches();
    }

    /** A tree path is a non-empty list of non-empty segments with no "." or "..". */
    /** Whether a name directly in a work folder is one the app keeps for itself: the manifest, the cover, or {@code .kikoto/}. */
    static boolean isReservedRootName(String name) {
        return name != null && RESERVED_ROOT_NAME.matcher(name).matches();
    }

    static boolean isTreePath(String value) {
        if (value == null || value.isEmpty() || value.length() > 4096) return false;
        if (value.indexOf('\0') >= 0) return false;
        for (String segment : value.split("/", -1)) {
            if (segment.isEmpty() || ".".equals(segment) || "..".equals(segment)) return false;
        }
        return true;
    }

    /** A stored path stays inside its location: relative, with no empty, "." or ".." segment. */
    static boolean isSafeRelativePath(String value) {
        if (value == null || value.isEmpty() || value.indexOf('\\') >= 0 || value.indexOf('\0') >= 0) return false;
        for (String segment : value.split("/", -1)) {
            if (segment.isEmpty() || ".".equals(segment) || "..".equals(segment)) return false;
        }
        return true;
    }

    static boolean isDownloadSource(String value) {
        return value != null && DOWNLOAD_SOURCE.matcher(value).matches();
    }

    static boolean isLyricsSource(String value) {
        return value != null && LYRICS_SOURCE.matcher(value).matches();
    }

    /**
     * A strong entity tag as the server sent it, or null for a missing, weak,
     * or malformed one. Only a strong tag may validate an If-Range resume.
     */
    static String strongETag(String value) {
        if (value == null) return null;
        String trimmed = value.trim();
        return STRONG_ETAG.matcher(trimmed).matches() ? trimmed : null;
    }

    static boolean isCoverSource(String value) {
        return value != null && !value.contains("/../") && !value.contains("/./") && COVER_SOURCE.matcher(value).matches();
    }

    /** The absolute URL of a server-relative route on the configured server. */
    static String serverUrl(String serverUrl, String route) {
        String base = serverUrl == null ? "" : serverUrl.trim();
        while (base.endsWith("/")) base = base.substring(0, base.length() - 1);
        return base + route;
    }

    /**
     * Makes one name safe on FAT and other common file systems: drops
     * {@code \ / : * ? " < > |} and control characters, trailing dots and
     * spaces, and cuts the UTF-8 length with a short hash so cut names stay
     * distinct.
     */
    static String sanitizeName(String name) {
        StringBuilder result = new StringBuilder(name.length());
        for (int index = 0; index < name.length(); ) {
            int codePoint = name.codePointAt(index);
            index += Character.charCount(codePoint);
            if (codePoint < 0x20 || codePoint == 0x7f || "\\/:*?\"<>|".indexOf(codePoint) >= 0) continue;
            result.appendCodePoint(codePoint);
        }
        int end = result.length();
        while (end > 0 && (result.charAt(end - 1) == '.' || result.charAt(end - 1) == ' ')) end--;
        String cleaned = result.substring(0, end);
        if (cleaned.isEmpty()) cleaned = "_";
        if (utf8Length(cleaned) <= MAX_NAME_BYTES) return cleaned;
        return truncate(cleaned, name);
    }

    private static String truncate(String cleaned, String original) {
        String hash = "~" + shortHash(original);
        int dot = cleaned.lastIndexOf('.');
        String extension = dot > 0 ? cleaned.substring(dot) : "";
        if (utf8Length(extension) > MAX_KEPT_EXTENSION_BYTES) extension = "";
        String stem = extension.isEmpty() ? cleaned : cleaned.substring(0, dot);
        int budget = MAX_NAME_BYTES - utf8Length(hash) - utf8Length(extension);
        StringBuilder kept = new StringBuilder();
        int used = 0;
        for (int index = 0; index < stem.length(); ) {
            int codePoint = stem.codePointAt(index);
            int size = utf8Length(new String(Character.toChars(codePoint)));
            if (used + size > budget) break;
            kept.appendCodePoint(codePoint);
            used += size;
            index += Character.charCount(codePoint);
        }
        String stemPart = kept.toString();
        while (stemPart.endsWith(" ") || stemPart.endsWith(".")) stemPart = stemPart.substring(0, stemPart.length() - 1);
        return stemPart + hash + extension;
    }

    /**
     * The stored path for a tree path: each segment sanitized, a first segment
     * that would take a reserved name at the work folder's root prefixed with
     * {@code _}, and a suffix when the result collides, ignoring case, with a
     * path already used in the work.
     */
    static String storedPath(String treePath, Collection<String> usedStoredPaths) {
        String[] segments = treePath.split("/", -1);
        StringBuilder path = new StringBuilder();
        for (int index = 0; index < segments.length; index++) {
            String segment = sanitizeName(segments[index]);
            if (index == 0 && RESERVED_ROOT_NAME.matcher(segment).matches()) segment = sanitizeName("_" + segment);
            if (index > 0) path.append('/');
            path.append(segment);
        }
        Set<String> used = new HashSet<>();
        for (String value : usedStoredPaths) {
            String key = value.toLowerCase(Locale.ROOT);
            used.add(key);
            used.add(key + PART_SUFFIX);
        }
        String candidate = path.toString();
        if (!collides(candidate, used)) return candidate;
        int slash = candidate.lastIndexOf('/');
        String parent = slash < 0 ? "" : candidate.substring(0, slash + 1);
        String name = candidate.substring(slash + 1);
        int dot = name.lastIndexOf('.');
        String stem = dot > 0 ? name.substring(0, dot) : name;
        String extension = dot > 0 ? name.substring(dot) : "";
        for (int counter = 2; ; counter++) {
            String suffix = " (" + counter + ")";
            String nextName = sanitizeName(stem + suffix + extension);
            if (!nextName.endsWith(suffix + extension)) {
                nextName = sanitizeName(shortHash(treePath) + suffix + extension);
            }
            String next = parent + nextName;
            if (!collides(next, used)) return next;
        }
    }

    private static boolean collides(String candidate, Set<String> used) {
        String key = candidate.toLowerCase(Locale.ROOT);
        return used.contains(key) || used.contains(key + PART_SUFFIX) ||
            (key.endsWith(PART_SUFFIX) && used.contains(key.substring(0, key.length() - PART_SUFFIX.length())));
    }

    static String mimeType(String name) {
        String lower = name.toLowerCase(Locale.ROOT);
        int dot = lower.lastIndexOf('.');
        String extension = dot < 0 ? "" : lower.substring(dot + 1);
        switch (extension) {
            case "mp3": return "audio/mpeg";
            case "m4a":
            case "m4b":
            case "mp4a": return "audio/mp4";
            case "aac": return "audio/aac";
            case "flac": return "audio/flac";
            case "wav": return "audio/wav";
            case "ogg":
            case "oga": return "audio/ogg";
            case "opus": return "audio/ogg";
            case "weba":
            case "webm": return "audio/webm";
            case "mka": return "audio/x-matroska";
            case "vtt": return "text/vtt";
            case "srt": return "application/x-subrip";
            case "lrc":
            case "txt": return "text/plain";
            case "ass":
            case "ssa": return "text/plain";
            case "json": return "application/json";
            case "jpg":
            case "jpeg": return "image/jpeg";
            case "png": return "image/png";
            case "webp": return "image/webp";
            case "gif": return "image/gif";
            case "avif": return "image/avif";
            case "bmp": return "image/bmp";
            case "pdf": return "application/pdf";
            default: return "application/octet-stream";
        }
    }

    /** The cover file extension for a response type, or from the route when the type says nothing. */
    static String coverExtension(String contentType, String route) {
        String type = contentType == null ? "" : contentType.split(";")[0].trim().toLowerCase(Locale.ROOT);
        switch (type) {
            case "image/jpeg":
            case "image/jpg": return "jpg";
            case "image/png": return "png";
            case "image/webp": return "webp";
            case "image/gif": return "gif";
            case "image/avif": return "avif";
            default: break;
        }
        String path = route == null ? "" : route.split("[?#]")[0];
        int dot = path.lastIndexOf('.');
        int slash = path.lastIndexOf('/');
        if (dot > slash && dot < path.length() - 1) {
            String extension = path.substring(dot + 1).toLowerCase(Locale.ROOT);
            if (extension.matches("^(?:jpg|jpeg|png|webp|gif|avif)$")) return "jpeg".equals(extension) ? "jpg" : extension;
        }
        return "jpg";
    }

    static int utf8Length(String value) {
        return value.getBytes(StandardCharsets.UTF_8).length;
    }

    private static String shortHash(String value) {
        try {
            byte[] digest = MessageDigest.getInstance("SHA-256").digest(value.getBytes(StandardCharsets.UTF_8));
            StringBuilder hex = new StringBuilder();
            for (int index = 0; hex.length() < HASH_CHARS; index++) {
                hex.append(String.format(Locale.ROOT, "%02x", digest[index] & 0xff));
            }
            return hex.substring(0, HASH_CHARS);
        } catch (NoSuchAlgorithmException error) {
            throw new IllegalStateException(error);
        }
    }
}
