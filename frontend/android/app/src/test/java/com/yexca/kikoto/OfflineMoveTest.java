package com.yexca.kikoto;

import static com.yexca.kikoto.OfflineTestSupport.CODE;
import static com.yexca.kikoto.OfflineTestSupport.SERVER;
import static com.yexca.kikoto.OfflineTestSupport.file;
import static com.yexca.kikoto.OfflineTestSupport.privateLocation;
import static com.yexca.kikoto.OfflineTestSupport.request;
import static com.yexca.kikoto.OfflineTestSupport.summary;
import static com.yexca.kikoto.OfflineTestSupport.treeLocation;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertSame;
import static org.junit.Assert.assertTrue;
import static org.junit.Assert.fail;

import java.io.File;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.List;

import org.json.JSONObject;
import org.junit.After;
import org.junit.Before;
import org.junit.Test;

public class OfflineMoveTest {
    private static final String TREE = "content://com.android.externalstorage.documents/tree/primary%3AExample";
    private static final String AUDIO = "0123456789";
    private static final String TEXT = "WEBVTT";

    private File temp;
    private OfflineTestSupport.FakeHost host;
    private OfflineTestSupport.FakeTreeRoot tree;
    private OfflineLibrary library;

    @Before
    public void createLibrary() throws Exception {
        temp = Files.createTempDirectory("kikoto-move").toFile();
        host = new OfflineTestSupport.FakeHost(temp);
        tree = host.addTree(TREE);
        library = new OfflineLibrary(host.offlineDirectory(), host);
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
    }

    @After
    public void deleteTemp() {
        OfflineTestSupport.deleteRecursively(temp);
    }

    @Test
    public void aMoveCopiesThenSwitchesThenDeletesTheSourceAndPlaysFromTheSourceUntilTheSwitch() throws Exception {
        downloadTo(privateLocation(), new File(temp, "files/Kikoto"));
        library.move(CODE, treeLocation(TREE));
        assertEquals(1, host.moveSchedules);
        assertEquals("queued", summary(library, CODE).getJSONObject("move").getString("state"));

        List<OfflineRoot> servedDuringCopy = new ArrayList<>();
        OfflineMover.Outcome outcome = new OfflineMover(library).run(() -> false, code -> {
            OfflineLibrary.Served served = library.file(CODE, "mp3/01.mp3");
            if (served != null) servedDuringCopy.add(served.root);
        });

        assertEquals(OfflineMover.Outcome.IDLE, outcome);
        assertSame("the first look, before any copy, is the source", host.privateRoot, servedDuringCopy.get(0));
        File moved = new File(temp, "tree-0/Kikoto/" + CODE);
        assertEquals(AUDIO, OfflineTestSupport.read(new File(moved, "mp3/01.mp3")));
        assertEquals(TEXT, OfflineTestSupport.read(new File(moved, "mp3/01.vtt")));
        assertTrue(new File(moved, "manifest.json").isFile());
        assertFalse(new File(temp, "files/Kikoto/" + CODE).exists());
        JSONObject summary = summary(library, CODE);
        assertEquals("tree", summary.getJSONObject("location").getString("kind"));
        assertEquals("complete", summary.getString("state"));
        assertTrue(summary.isNull("move"));
        assertSame(tree, library.file(CODE, "mp3/01.mp3").root);
        // The moved copy reads back through the document URIs the target gave it.
        try (OfflineRoot.Handle handle = tree.openRead(library.file(CODE, "mp3/01.mp3").entry)) {
            assertEquals(AUDIO.length(), handle.channel.size());
        }
    }

    @Test
    public void aCancelDuringTheCopyDeletesThePartialTargetAndKeepsTheSource() throws Exception {
        downloadTo(privateLocation(), new File(temp, "files/Kikoto"));
        library.move(CODE, treeLocation(TREE));

        new OfflineMover(library).run(() -> false, code -> {
            try {
                library.cancelMove(code);
            } catch (OfflineException error) {
                throw new AssertionError(error);
            }
        });

        assertFalse(new File(temp, "tree-0/Kikoto/" + CODE).exists());
        assertEquals(AUDIO, OfflineTestSupport.read(new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3")));
        JSONObject summary = summary(library, CODE);
        assertEquals("private", summary.getJSONObject("location").getString("kind"));
        assertTrue(summary.isNull("move"));
        assertSame(host.privateRoot, library.file(CODE, "mp3/01.mp3").root);
    }

    @Test
    public void aCrashBeforeTheSwitchKeepsTheSourceLiveAndDeletesThePartialTarget() throws Exception {
        downloadTo(privateLocation(), new File(temp, "files/Kikoto"));
        library.move(CODE, treeLocation(TREE));
        // The process dies after copying everything, even the target's manifest, but before the index switched.
        assertNotNull(library.nextMove());
        File partial = new File(temp, "tree-0/Kikoto/" + CODE);
        OfflineTestSupport.write(new File(partial, "mp3/01.mp3"), AUDIO);
        Files.copy(new File(temp, "files/Kikoto/" + CODE + "/manifest.json").toPath(), new File(partial, "manifest.json").toPath());

        OfflineLibrary restarted = new OfflineLibrary(host.offlineDirectory(), host);

        JSONObject summary = summary(restarted, CODE);
        assertEquals("private", summary.getJSONObject("location").getString("kind"));
        assertEquals("queued", summary.getJSONObject("move").getString("state"));
        assertFalse(partial.exists());
        assertSame(host.privateRoot, restarted.file(CODE, "mp3/01.mp3").root);
        assertEquals(1, restarted.list().getJSONArray("works").length());

        assertEquals(OfflineMover.Outcome.IDLE, new OfflineMover(restarted).run(() -> false, code -> {}));
        assertEquals("tree", summary(restarted, CODE).getJSONObject("location").getString("kind"));
    }

    @Test
    public void removingAFailedMoveCleansItsPartialTargetBeforeReleasingTheFolder() throws Exception {
        downloadTo(privateLocation(), new File(temp, "files/Kikoto"));
        library.move(CODE, treeLocation(TREE));
        assertNotNull(library.nextMove());
        File partial = new File(temp, "tree-0/Kikoto/" + CODE);
        OfflineTestSupport.write(new File(partial, "mp3/01.mp3"), "012");
        library.endMove(CODE, OfflineException.IO, false);

        tree.failDelete = true;
        try {
            library.remove(CODE);
            fail("The journal is still needed to clean up the partial copy.");
        } catch (OfflineException error) {
            assertEquals(OfflineException.LOCATION_UNAVAILABLE, error.code);
        }
        assertSame(host.privateRoot, library.file(CODE, "mp3/01.mp3").root);
        assertFalse(host.released.contains(TREE));
        library.cancelMove(CODE);
        tree.failDelete = false;
        library.remove(CODE);

        assertFalse(partial.exists());
        assertFalse(new File(temp, "files/Kikoto/" + CODE).exists());
        assertTrue(host.released.contains(TREE));
    }

    @Test
    public void removingAWorkLeavesAnUnrelatedFolderThatAppearedWhileQueued() throws Exception {
        downloadTo(privateLocation(), new File(temp, "files/Kikoto"));
        library.move(CODE, treeLocation(TREE));
        File unrelated = new File(temp, "tree-0/Kikoto/" + CODE + "/notes.txt");
        OfflineTestSupport.write(unrelated, "unrelated");
        new OfflineMover(library).run(() -> false, code -> {});
        library.remove(CODE);
        assertEquals("unrelated", OfflineTestSupport.read(unrelated));
    }

    @Test
    public void aMoveLeavesFilesTheAppDidNotWriteInTheSource() throws Exception {
        downloadTo(privateLocation(), new File(temp, "files/Kikoto"));
        File notes = new File(temp, "files/Kikoto/" + CODE + "/notes.txt");
        OfflineTestSupport.write(notes, "user notes");

        library.move(CODE, treeLocation(TREE));
        new OfflineMover(library).run(() -> false, code -> {});

        assertEquals("tree", summary(library, CODE).getJSONObject("location").getString("kind"));
        assertEquals("user notes", OfflineTestSupport.read(notes));
        assertFalse(new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3").exists());
        assertFalse(new File(temp, "files/Kikoto/" + CODE + "/manifest.json").exists());
        assertFalse(new File(temp, "tree-0/Kikoto/" + CODE + "/notes.txt").exists());
    }

    @Test
    public void aSwitchWhoseIndexCannotBeWrittenKeepsTheSourceLive() throws Exception {
        library.setLocation(treeLocation(TREE));
        downloadTo(null, new File(temp, "tree-0/Kikoto"));
        library.move(CODE, privateLocation());
        // A folder in the index file's place makes every write of the index fail.
        File index = new File(host.offlineDirectory(), "index.json");
        assertTrue(index.delete());
        OfflineTestSupport.write(new File(index, "blocker"), "x");

        new OfflineMover(library).run(() -> false, code -> {});

        JSONObject summary = summary(library, CODE);
        assertEquals("tree", summary.getJSONObject("location").getString("kind"));
        assertEquals("failed", summary.getJSONObject("move").getString("state"));
        assertSame(tree, library.file(CODE, "mp3/01.mp3").root);
        assertEquals(AUDIO, OfflineTestSupport.read(new File(temp, "tree-0/Kikoto/" + CODE + "/mp3/01.mp3")));
        assertFalse(new File(temp, "files/Kikoto/" + CODE).exists());
        assertFalse(host.released.contains(TREE));

        OfflineTestSupport.deleteRecursively(index);
        OfflineLibrary restarted = new OfflineLibrary(host.offlineDirectory(), host);
        assertEquals("tree", summary(restarted, CODE).getJSONObject("location").getString("kind"));
        assertEquals(AUDIO, OfflineTestSupport.read(new File(temp, "tree-0/Kikoto/" + CODE + "/mp3/01.mp3")));
    }

    @Test
    public void aSourceLeftAfterTheSwitchIsDeletedAtTheNextStart() throws Exception {
        library.setLocation(treeLocation(TREE));
        downloadTo(null, new File(temp, "tree-0/Kikoto"));
        library.setLocation(privateLocation());
        tree.failDelete = true;

        library.move(CODE, privateLocation());
        new OfflineMover(library).run(() -> false, code -> {});

        // The target is live although the old copy could not be deleted yet.
        assertEquals("private", summary(library, CODE).getJSONObject("location").getString("kind"));
        assertSame(host.privateRoot, library.file(CODE, "mp3/01.mp3").root);
        assertTrue(new File(temp, "tree-0/Kikoto/" + CODE).exists());
        assertFalse(host.released.contains(TREE));

        tree.failDelete = false;
        OfflineLibrary restarted = new OfflineLibrary(host.offlineDirectory(), host);
        assertEquals(1, restarted.list().getJSONArray("works").length());

        assertFalse(new File(temp, "tree-0/Kikoto/" + CODE).exists());
        assertEquals(AUDIO, OfflineTestSupport.read(new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3")));
        // The folder holds no download any more, so its grant goes.
        assertTrue(host.released.contains(TREE));
    }

    @Test
    public void aMoveOutOfAFolderReleasesItsGrantOnceNothingIsLeft() throws Exception {
        library.setLocation(treeLocation(TREE));
        downloadTo(null, new File(temp, "tree-0/Kikoto"));
        library.setLocation(privateLocation());
        assertFalse(host.released.contains(TREE));

        library.move(CODE, privateLocation());
        new OfflineMover(library).run(() -> false, code -> {});

        assertTrue(host.released.contains(TREE));
        assertFalse(new File(temp, "tree-0/Kikoto/" + CODE).exists());
    }

    @Test
    public void aDownloadInProgressCannotMoveUntilItIsPaused() throws Exception {
        library.setLocation(privateLocation());
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));

        assertMoveRefused(OfflineException.BUSY);

        library.pause(CODE);
        library.move(CODE, treeLocation(TREE));
        assertEquals("queued", summary(library, CODE).getJSONObject("move").getString("state"));
        // The paused download does not run while the move holds its files.
        library.resume(CODE);
        assertTrue(library.nextJob() == null);
    }

    @Test
    public void aTargetFolderOfTheSameCodeIsNeverOverwritten() throws Exception {
        downloadTo(privateLocation(), new File(temp, "files/Kikoto"));
        File unrelated = new File(temp, "tree-0/Kikoto/" + CODE + "/notes.txt");
        OfflineTestSupport.write(unrelated, "someone else's file");

        assertMoveRefused(OfflineException.TARGET_EXISTS);

        assertEquals("someone else's file", OfflineTestSupport.read(unrelated));
        assertTrue(summary(library, CODE).isNull("move"));
    }

    @Test
    public void aMoveThatDoesNotFitIsRefused() throws Exception {
        downloadTo(privateLocation(), new File(temp, "files/Kikoto"));
        tree.free = 4L * 1024 * 1024;

        assertMoveRefused(OfflineException.INSUFFICIENT_SPACE);
    }

    @Test
    public void aWorkInAnUnavailableFolderCannotMove() throws Exception {
        library.setLocation(treeLocation(TREE));
        downloadTo(null, new File(temp, "tree-0/Kikoto"));
        host.granted.remove(TREE);

        try {
            library.move(CODE, privateLocation());
            fail("move should refuse");
        } catch (OfflineException error) {
            assertEquals(OfflineException.LOCATION_UNAVAILABLE, error.code);
        }
    }

    /** Downloads one audio file and its lyrics to {@code location}, writing their bytes under {@code base}. */
    private void downloadTo(JSONObject location, File base) throws Exception {
        if (location != null) library.setLocation(location);
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201), file("mp3/01.vtt", "text", 6L, 202)));
        complete(base, "mp3/01.mp3", AUDIO);
        complete(base, "mp3/01.vtt", TEXT);
        assertEquals("complete", summary(library, CODE).getString("state"));
    }

    private void complete(File base, String treePath, String content) throws Exception {
        OfflineTestSupport.write(new File(base, CODE + "/" + treePath), content);
        library.completeFile(CODE, treePath, new OfflineRoot.Entry(CODE + "/" + treePath, null), content.length());
    }

    private void assertMoveRefused(String code) throws Exception {
        try {
            library.move(CODE, treeLocation(TREE));
            fail("move should refuse with " + code);
        } catch (OfflineException error) {
            assertEquals(code, error.code);
        }
    }
}
