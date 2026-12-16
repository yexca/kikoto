package com.yexca.kikoto;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.util.function.Function;

/**
 * Crash-safe metadata writes. A file is written under {@code <name>.tmp} and
 * renamed over the old one. A document tree cannot replace a file atomically,
 * so there the steps are write new, delete old, rename; a reader takes
 * whichever of the two files parses.
 */
final class OfflineMetadataFiles {
    static final String TMP_SUFFIX = ".tmp";
    private static final int MAX_METADATA_BYTES = 64 * 1024 * 1024;

    private OfflineMetadataFiles() {}

    /** Writes {@code text} as {@code parent/name} in a location and returns its entry. */
    static OfflineRoot.Entry write(OfflineRoot root, String parent, String name, String text) throws IOException {
        byte[] data = text.getBytes(StandardCharsets.UTF_8);
        OfflineRoot.Entry staleTmp = root.find(parent, name + TMP_SUFFIX);
        if (staleTmp != null) root.delete(staleTmp);
        OfflineRoot.Entry tmp = root.createFile(parent, name + TMP_SUFFIX);
        try (OfflineRoot.Handle handle = root.openWrite(tmp, 0)) {
            ByteBuffer buffer = ByteBuffer.wrap(data);
            while (buffer.hasRemaining()) handle.channel.write(buffer);
            handle.channel.force(true);
        }
        if (!root.replacesOnRename()) {
            OfflineRoot.Entry old = root.find(parent, name);
            if (old != null) root.delete(old);
        }
        return root.rename(tmp, name);
    }

    /**
     * Reads {@code parent/name}, falling back to its {@code .tmp} copy when the
     * file is missing or does not parse, and returns the first that parses.
     */
    static <T> T read(OfflineRoot root, String parent, String name, Function<String, T> parser) throws IOException {
        T value = parse(readEntry(root, root.find(parent, name)), parser);
        if (value != null) return value;
        return parse(readEntry(root, root.find(parent, name + TMP_SUFFIX)), parser);
    }

    private static String readEntry(OfflineRoot root, OfflineRoot.Entry entry) throws IOException {
        if (entry == null) return null;
        try (OfflineRoot.Handle handle = root.openRead(entry)) {
            long size = handle.channel.size();
            if (size > MAX_METADATA_BYTES) return null;
            ByteBuffer buffer = ByteBuffer.allocate((int) size);
            while (buffer.hasRemaining()) {
                if (handle.channel.read(buffer) < 0) break;
            }
            return new String(buffer.array(), 0, buffer.position(), StandardCharsets.UTF_8);
        }
    }

    private static <T> T parse(String text, Function<String, T> parser) {
        return text == null ? null : parser.apply(text);
    }

    /** Writes a private file in app storage through a temporary file and a rename. */
    static void writePrivate(File file, String text) throws IOException {
        File parent = file.getParentFile();
        if (parent != null && !parent.isDirectory() && !parent.mkdirs()) {
            throw new IOException("Could not create the offline metadata folder.");
        }
        File tmp = new File(file.getPath() + TMP_SUFFIX);
        try {
            try (FileOutputStream output = new FileOutputStream(tmp)) {
                output.write(text.getBytes(StandardCharsets.UTF_8));
                output.getFD().sync();
            }
            if (!tmp.renameTo(file)) throw new IOException("Could not replace offline metadata.");
        } catch (IOException error) {
            // A copy that never became the file must not be read back as if it had.
            tmp.delete();
            throw error;
        }
    }

    /** Reads a private file, or its temporary copy when the file is missing or does not parse. */
    static <T> T readPrivate(File file, Function<String, T> parser) {
        T value = parse(readPrivateText(file), parser);
        if (value != null) return value;
        return parse(readPrivateText(new File(file.getPath() + TMP_SUFFIX)), parser);
    }

    private static String readPrivateText(File file) {
        if (!file.isFile() || file.length() > MAX_METADATA_BYTES) return null;
        try (InputStream input = new FileInputStream(file)) {
            ByteArrayOutputStream output = new ByteArrayOutputStream((int) Math.max(16, file.length()));
            byte[] buffer = new byte[16 * 1024];
            int count;
            while ((count = input.read(buffer)) >= 0) output.write(buffer, 0, count);
            return new String(output.toByteArray(), StandardCharsets.UTF_8);
        } catch (IOException error) {
            return null;
        }
    }
}
