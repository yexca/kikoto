package com.yexca.kikoto;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotEquals;
import static org.junit.Assert.assertTrue;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;

import org.junit.Test;

public class OfflinePathsTest {
    @Test
    public void namesLoseCharactersFatRejectsAndTrailingDotsAndSpaces() {
        assertEquals("ab c d.mp3", OfflinePaths.sanitizeName("a\\b/: c*?\"<>|\u0001 d.mp3"));
        assertEquals("track", OfflinePaths.sanitizeName("track. . "));
        assertEquals("_", OfflinePaths.sanitizeName("..."));
        assertEquals("例の音声.mp3", OfflinePaths.sanitizeName("例の音声.mp3"));
    }

    @Test
    public void longNamesAreCutWithinTheByteLimitAndStayDistinct() {
        String stem = repeat("音", 120);
        String first = OfflinePaths.sanitizeName(stem + "A.flac");
        String second = OfflinePaths.sanitizeName(stem + "B.flac");

        assertTrue(OfflinePaths.utf8Length(first) <= OfflinePaths.MAX_NAME_BYTES);
        assertTrue(OfflinePaths.utf8Length(first + OfflinePaths.PART_SUFFIX) <= 255);
        assertTrue(first.endsWith(".flac"));
        assertNotEquals(first, second);
        // Cutting never splits a character.
        assertFalse(first.contains("�"));
    }

    @Test
    public void storedPathsKeepTheWorkFolderRootFreeForManifestCoverAndPrivateData() {
        List<String> none = Collections.emptyList();

        assertEquals("_manifest.json", OfflinePaths.storedPath("manifest.json", none));
        assertEquals("_manifest.json.tmp", OfflinePaths.storedPath("manifest.json.tmp", none));
        assertEquals("_cover.jpg", OfflinePaths.storedPath("cover.jpg", none));
        assertEquals("_.kikoto/lyrics/1.json", OfflinePaths.storedPath(".kikoto/lyrics/1.json", none));
        assertEquals("mp3/cover.jpg", OfflinePaths.storedPath("mp3/cover.jpg", none));
    }

    @Test
    public void storedPathsThatCollideIgnoringCaseGetASuffix() {
        List<String> used = new ArrayList<>(Arrays.asList("mp3/Track.mp3"));

        assertEquals("mp3/track (2).mp3", OfflinePaths.storedPath("mp3/track.mp3", used));
        // A name that would equal another file's download in progress is taken too.
        assertEquals("mp3/Track.mp3 (2).part", OfflinePaths.storedPath("mp3/Track.mp3.part", used));
    }

    @Test
    public void onlyTheThreeDownloadRoutesAreAccepted() {
        assertTrue(OfflinePaths.isDownloadSource("/api/media/201/download"));
        assertTrue(OfflinePaths.isLyricsSource("/api/media/202/text?format=lyrics"));
        assertTrue(OfflinePaths.isCoverSource("/api/assets/covers/RJ00000000.jpg"));

        assertFalse(OfflinePaths.isDownloadSource("/api/media/201/stream"));
        assertFalse(OfflinePaths.isDownloadSource("https://source.example.invalid/api/media/201/download"));
        assertFalse(OfflinePaths.isLyricsSource("/api/media/202/text"));
        assertFalse(OfflinePaths.isCoverSource("/api/assets/covers/../manual/x"));
    }

    private static String repeat(String value, int count) {
        StringBuilder result = new StringBuilder();
        for (int index = 0; index < count; index++) result.append(value);
        return result.toString();
    }
}
