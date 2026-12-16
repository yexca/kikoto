package com.yexca.kikoto;

import java.io.Closeable;
import java.io.IOException;
import java.nio.channels.FileChannel;
import java.util.List;

/**
 * One storage location for offline downloads. Paths are relative to the
 * location's {@code Kikoto/} folder and use {@code /} between segments, such
 * as {@code RJ00000000/mp3/01.mp3}. The downloader, the offline URL server,
 * and the manifest code depend only on this interface.
 */
interface OfflineRoot {
    /** Whether the location can be read and written now. */
    boolean available();

    /** Free bytes on the location's volume, or null when unknown. */
    Long freeBytes();

    /** Whether {@link #rename} replaces an existing file atomically. */
    boolean replacesOnRename();

    /** The folder names directly under {@code Kikoto/}. */
    List<String> listFolders() throws IOException;

    /** An entry for a known path, with the document URI the manifest recorded, if any. */
    Entry entry(String path, String uri);

    /** The names directly in the folder at {@code path}, or null when there is no such folder. */
    List<String> list(String path) throws IOException;

    /** The child named {@code name} of the folder at {@code parentPath}, or null when there is none. */
    Entry find(String parentPath, String name) throws IOException;

    /** Returns the file named {@code name} in {@code parentPath}, creating it and missing folders first. */
    Entry createFile(String parentPath, String name) throws IOException;

    /** Renames within the same folder and returns the entry under its new name and URI. */
    Entry rename(Entry entry, String newName) throws IOException;

    /** Deletes a file or a folder with everything in it; a missing entry is not an error. */
    void delete(Entry entry) throws IOException;

    /** The file's length, or -1 when it does not exist. */
    long length(Entry entry) throws IOException;

    /** Opens a file for reading with a seekable channel. */
    Handle openRead(Entry entry) throws IOException;

    /** Opens a file for writing, cut to {@code offset} bytes and positioned there. */
    Handle openWrite(Entry entry, long offset) throws IOException;

    final class Entry {
        final String path;
        final String uri;

        Entry(String path, String uri) {
            this.path = path;
            this.uri = uri == null || uri.isEmpty() ? null : uri;
        }

        String name() {
            int slash = path.lastIndexOf('/');
            return slash < 0 ? path : path.substring(slash + 1);
        }

        String parent() {
            int slash = path.lastIndexOf('/');
            return slash < 0 ? "" : path.substring(0, slash);
        }
    }

    /** A file channel together with whatever must be closed with it. */
    final class Handle implements Closeable {
        final FileChannel channel;
        private final Closeable[] owners;

        Handle(FileChannel channel, Closeable... owners) {
            this.channel = channel;
            this.owners = owners;
        }

        @Override
        public void close() throws IOException {
            IOException failure = null;
            try {
                channel.close();
            } catch (IOException error) {
                failure = error;
            }
            for (Closeable owner : owners) {
                if (owner == null) continue;
                try {
                    owner.close();
                } catch (IOException error) {
                    if (failure == null) failure = error;
                }
            }
            if (failure != null) throw failure;
        }
    }
}
