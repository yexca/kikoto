package com.yexca.kikoto;

import static com.yexca.kikoto.OfflineTestSupport.CODE;
import static com.yexca.kikoto.OfflineTestSupport.SERVER;
import static com.yexca.kikoto.OfflineTestSupport.file;
import static com.yexca.kikoto.OfflineTestSupport.mapping;
import static com.yexca.kikoto.OfflineTestSupport.request;
import static com.yexca.kikoto.OfflineTestSupport.summary;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;
import static org.junit.Assert.fail;

import java.io.File;
import java.nio.file.Files;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.After;
import org.junit.Before;
import org.junit.Test;

public class OfflineLibraryTest {
    private static final String TREE = "content://com.android.externalstorage.documents/tree/primary%3AExample";

    private File temp;
    private OfflineTestSupport.FakeHost host;
    private OfflineLibrary library;

    @Before
    public void createLibrary() throws Exception {
        temp = Files.createTempDirectory("kikoto-offline").toFile();
        host = new OfflineTestSupport.FakeHost(temp);
        library = new OfflineLibrary(host.offlineDirectory(), host);
        library.setLocation(OfflineTestSupport.privateLocation());
    }

    @After
    public void deleteTemp() {
        OfflineTestSupport.deleteRecursively(temp);
    }

    @Test
    public void enqueueNeedsTheSignedInOwnerOfTheMappingServer() throws Exception {
        JSONObject request = request(SERVER, file("mp3/01.mp3", "audio", 10L, 201));
        assertRefused(OfflineException.NEEDS_LOGIN, request);

        library.setOwner(new OfflineRecord.Owner("http://192.0.2.10:7659", 1));
        assertRefused(OfflineException.NEEDS_LOGIN, request);

        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request);
        assertEquals("queued", summary(library, CODE).getString("state"));
        assertEquals(1, host.notificationRequests);
    }

    @Test
    public void aFirstDownloadWaitsForTheUserToChooseALocation() throws Exception {
        OfflineTestSupport.deleteRecursively(host.offlineDirectory());
        OfflineLibrary fresh = new OfflineLibrary(host.offlineDirectory(), host);
        fresh.setOwner(new OfflineRecord.Owner(SERVER, 1));
        assertTrue(fresh.locations().isNull("current"));

        try {
            fresh.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
            fail("enqueue should ask for a location");
        } catch (OfflineException error) {
            assertEquals(OfflineException.LOCATION_REQUIRED, error.code);
        }
        assertNull(summary(fresh, CODE));
        assertFalse(new File(temp, "files/Kikoto/" + CODE).exists());

        fresh.setLocation(OfflineTestSupport.privateLocation());
        fresh.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        JSONObject locations = fresh.locations();
        assertEquals("private", locations.getJSONObject("current").getString("kind"));
        assertTrue(locations.getBoolean("hideFromMediaSupported"));
    }

    @Test
    public void settingsFromBeforeTheChoiceCountAppStorageAsNotChosen() throws Exception {
        OfflineTestSupport.deleteRecursively(host.offlineDirectory());
        OfflineTestSupport.write(new File(host.offlineDirectory(), "settings.json"), "{\"location\":\"private\",\"wifiOnly\":false}");

        OfflineLibrary upgraded = new OfflineLibrary(host.offlineDirectory(), host);

        assertTrue(upgraded.locations().isNull("current"));
        assertFalse(upgraded.options().getBoolean("wifiOnly"));
        assertTrue(upgraded.options().getBoolean("readLocal"));
    }

    @Test
    public void anUnusableChosenFolderAsksAgainWhileItsDownloadsStay() throws Exception {
        host.addTree(TREE);
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));

        host.granted.remove(TREE);
        JSONObject locations = library.locations();
        assertFalse(locations.getBoolean("currentAvailable"));
        JSONObject another = request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)).put("primaryCode", "RJ00000001");
        try {
            library.enqueue(another);
            fail("enqueue should ask for a location");
        } catch (OfflineException error) {
            assertEquals(OfflineException.LOCATION_REQUIRED, error.code);
        }
        assertEquals("location-unavailable", summary(library, CODE).getString("state"));
    }

    @Test
    public void enqueueRefusesADownloadThatDoesNotFit() throws Exception {
        OfflineTestSupport.FakeTreeRoot tree = host.addTree(TREE);
        tree.free = 4L * 1024 * 1024;
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));

        assertRefused(OfflineException.INSUFFICIENT_SPACE, request(SERVER, file("mp3/01.mp3", "audio", 8L * 1024 * 1024, 201)));
        assertNull(summary(library, CODE));
    }

    @Test
    public void enqueueRejectsRoutesOutsideTheDownloadRoutes() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        JSONObject streamed = file("mp3/01.mp3", "audio", 10L, 201).put("source", "/api/media/201/stream");
        assertRefused(OfflineException.INVALID_REQUEST, request(SERVER, streamed));

        JSONObject escaping = file("../01.mp3", "audio", 10L, 201);
        assertRefused(OfflineException.INVALID_REQUEST, request(SERVER, escaping));
    }

    @Test
    public void enqueueAgainMergesFilesAndReplacesOnlyThisServersMapping() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        completeOnDisk("mp3/01.mp3", "0123456789");
        library.remap(CODE, mapping("https://kikoto.example.test", "mp3/01.mp3"), new JSONObject().put("id", 99));

        JSONObject again = request(SERVER, file("mp3/01.mp3", "audio", 12L, 201), file("mp3/02.mp3", "audio", 20L, 202));
        again.getJSONObject("mapping").put("workId", 13);
        library.enqueue(again);

        JSONObject work = library.work(CODE).getJSONObject("work");
        JSONArray files = work.getJSONArray("files");
        assertEquals(2, files.length());
        assertEquals("complete", files.getJSONObject(0).getString("state"));
        assertEquals(10L, files.getJSONObject(0).getLong("size"));
        assertEquals("pending", files.getJSONObject(1).getString("state"));
        JSONObject servers = work.getJSONObject("servers");
        assertEquals(13, servers.getJSONObject(SERVER).getInt("workId"));
        assertTrue(servers.has("https://kikoto.example.test"));
        assertEquals(12, work.getJSONObject("detail").getInt("id"));
    }

    @Test
    public void manifestInTheWorkFolderHoldsNoAccountOrServerData() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        JSONObject request = request(SERVER, file("mp3/01.mp3", "audio", 10L, 201));
        request.put("cover", "/api/assets/covers/RJ00000000.jpg");
        library.enqueue(request);

        String manifest = OfflineTestSupport.read(new File(temp, "files/Kikoto/" + CODE + "/manifest.json"));
        for (String forbidden : new String[] {"127.0.0.1", "7659", "/api/", "workId", "locationId", "mediaItemId", "userId", "synthetic-token"}) {
            assertFalse("manifest contains " + forbidden, manifest.contains(forbidden));
        }
        assertTrue(manifest.contains("Example Work"));
    }

    @Test
    public void anotherAccountOrSigningOutPausesAsNeedsLoginAndKeepsTheDownload() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));

        library.setOwner(new OfflineRecord.Owner(SERVER, 2));
        assertEquals("needs-login", summary(library, CODE).getString("state"));
        assertNull(library.nextJob());

        library.setOwner(null);
        JSONObject summary = summary(library, CODE);
        assertEquals("needs-login", summary.getString("state"));
        assertEquals("needs-login", summary.getString("error"));
        assertTrue(new File(temp, "files/Kikoto/" + CODE + "/manifest.json").isFile());
        assertNotNull(library.work(CODE).getJSONObject("work").opt("detail"));

        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        assertEquals("queued", summary(library, CODE).getString("state"));
    }

    @Test
    public void aStoredServerOtherThanTheOwnersPausesAsNeedsLogin() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));

        host.serverUrl = "http://192.0.2.10:7659";

        assertEquals("needs-login", summary(library, CODE).getString("state"));
        assertNull(library.nextJob());
    }

    @Test
    public void aLostIndexIsRebuiltFromTheManifests() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        assertTrue(new File(host.offlineDirectory(), "index.json").delete());

        OfflineLibrary restarted = new OfflineLibrary(host.offlineDirectory(), host);

        JSONObject summary = summary(restarted, CODE);
        assertNotNull(summary);
        assertEquals("Example Work", summary.getString("title"));
        assertEquals(1, summary.getInt("fileCount"));
    }

    @Test
    public void pickingTheSameFolderAfterAReinstallRestoresItsWorks() throws Exception {
        host.addTree(TREE);
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        // A reinstall loses app storage and every folder grant.
        OfflineTestSupport.deleteRecursively(host.offlineDirectory());
        host.granted.clear();

        OfflineLibrary reinstalled = new OfflineLibrary(host.offlineDirectory(), host);
        assertNull(summary(reinstalled, CODE));

        host.granted.add(TREE);
        JSONObject location = reinstalled.addTree(TREE, "Example");

        assertEquals("tree", location.getString("kind"));
        JSONObject work = reinstalled.work(CODE).getJSONObject("work");
        assertEquals("Example Work", work.getString("title"));
        assertEquals(TREE, work.getJSONObject("location").getString("uri"));
        assertTrue(work.isNull("detail"));
        assertEquals(0, work.getJSONObject("servers").length());
    }

    @Test
    public void aRevokedFolderMarksItsWorksUnavailableWithoutDeletingThem() throws Exception {
        host.addTree(TREE);
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));

        host.granted.remove(TREE);
        JSONObject summary = summary(library, CODE);
        assertEquals("location-unavailable", summary.getString("state"));
        assertEquals("location-unavailable", summary.getString("error"));
        assertTrue(host.events.contains(OfflineLibrary.EVENT_LOCATION_UNAVAILABLE));
        assertNull(library.file(CODE, "mp3/01.mp3"));

        host.granted.add(TREE);
        assertEquals("queued", summary(library, CODE).getString("state"));
    }

    @Test
    public void aWorkRemovedWhileItsFolderIsGoneHasItsFilesDeletedWhenTheFolderReturns() throws Exception {
        OfflineTestSupport.FakeTreeRoot tree = host.addTree(TREE);
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        File folder = new File(temp, "tree-0/Kikoto/" + CODE);
        OfflineTestSupport.write(new File(folder, "notes.txt"), "user notes");

        tree.available = false;
        library.remove(CODE);
        assertEquals(0, library.list().getJSONArray("works").length());
        assertTrue(new File(folder, "manifest.json").isFile());
        assertFalse("the folder keeps its grant until the files are gone", host.released.contains(TREE));

        tree.available = true;
        OfflineLibrary restarted = new OfflineLibrary(host.offlineDirectory(), host);
        assertEquals(0, restarted.list().getJSONArray("works").length());
        assertFalse(new File(folder, "manifest.json").exists());
        assertEquals("user notes", OfflineTestSupport.read(new File(folder, "notes.txt")));

        OfflineLibrary again = new OfflineLibrary(host.offlineDirectory(), host);
        assertEquals(0, again.list().getJSONArray("works").length());
    }

    @Test
    public void aWorkWhoseEarlierCopyIsStillToBeDeletedIsNotDownloadedIntoIt() throws Exception {
        OfflineTestSupport.FakeTreeRoot tree = host.addTree(TREE);
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        tree.available = false;
        library.remove(CODE);
        tree.available = true;
        tree.failDelete = true;
        library = new OfflineLibrary(host.offlineDirectory(), host);

        assertRefused(OfflineException.IO, request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        assertEquals(0, library.list().getJSONArray("works").length());

        tree.failDelete = false;
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        assertEquals("queued", summary(library, CODE).getString("state"));
    }

    @Test
    public void removeDeletesTheFilesManifestAndMapping() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        completeOnDisk("mp3/01.mp3", "0123456789");

        library.remove(CODE);

        assertFalse(new File(temp, "files/Kikoto/" + CODE).exists());
        assertFalse(new File(host.offlineDirectory(), "works/" + CODE + ".json").exists());
        assertEquals(0, library.list().getJSONArray("works").length());
    }

    @Test
    public void aFolderOfTheSameCodeWithoutAManifestIsNeverTakenOver() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        File notes = new File(temp, "files/Kikoto/" + CODE + "/notes.txt");
        OfflineTestSupport.write(notes, "user notes");

        assertRefused(OfflineException.TARGET_EXISTS, request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));

        assertEquals("user notes", OfflineTestSupport.read(notes));
        assertFalse(new File(temp, "files/Kikoto/" + CODE + "/manifest.json").exists());
        assertEquals(0, library.list().getJSONArray("works").length());
    }

    @Test
    public void removeKeepsFilesTheAppDidNotWrite() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        completeOnDisk("mp3/01.mp3", "0123456789");
        File folder = new File(temp, "files/Kikoto/" + CODE);
        OfflineTestSupport.write(new File(folder, "notes.txt"), "user notes");
        OfflineTestSupport.write(new File(folder, "mp3/extra.txt"), "user extra");

        library.remove(CODE);

        assertEquals("user notes", OfflineTestSupport.read(new File(folder, "notes.txt")));
        assertEquals("user extra", OfflineTestSupport.read(new File(folder, "mp3/extra.txt")));
        assertFalse(new File(folder, "mp3/01.mp3").exists());
        assertFalse(new File(folder, "manifest.json").exists());
        assertEquals(0, library.list().getJSONArray("works").length());
    }

    @Test
    public void filesQueuedOnAnotherServerAreDroppedWhenThisServerQueuesTheWork() throws Exception {
        String other = "http://192.0.2.10:7659";
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        File part = partOnDisk("mp3/01.mp3", "01234");

        host.serverUrl = other;
        library.setOwner(new OfflineRecord.Owner(other, 1));
        assertEquals("needs-login", summary(library, CODE).getString("state"));
        library.enqueue(request(other, file("mp3/02.mp3", "audio", 10L, 301)));

        OfflineLibrary.Job job = library.nextJob();
        assertEquals(1, job.items.size());
        assertEquals("mp3/02.mp3", job.items.get(0).treePath);
        assertEquals("/api/media/301/download", job.items.get(0).source);
        assertFalse(part.exists());
        assertFalse(OfflineTestSupport.read(new File(temp, "files/Kikoto/" + CODE + "/manifest.json")).contains("mp3/01.mp3"));
    }

    @Test
    public void aPartialDownloadFromAnotherServerStartsOver() throws Exception {
        String other = "http://192.0.2.10:7659";
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        File part = partOnDisk("mp3/01.mp3", "01234");

        host.serverUrl = other;
        library.setOwner(new OfflineRecord.Owner(other, 1));
        library.enqueue(request(other, file("mp3/01.mp3", "audio", 10L, 301)));

        OfflineLibrary.Job job = library.nextJob();
        assertEquals("/api/media/301/download", job.items.get(0).source);
        assertFalse(part.exists());
    }

    @Test
    public void queueingMoreFilesKeepsTheSameServersPartialDownload() throws Exception {
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201)));
        File part = partOnDisk("mp3/01.mp3", "01234");

        library.enqueue(request(SERVER, file("mp3/01.mp3", "audio", 10L, 201), file("mp3/02.mp3", "audio", 10L, 202)));

        assertEquals("01234", OfflineTestSupport.read(part));
        assertEquals(2, library.nextJob().items.size());
    }

    @Test
    public void movingAwayFromAnEmptyFolderReleasesItsGrant() throws Exception {
        host.addTree(TREE);
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));

        library.setLocation(new JSONObject().put("kind", "private"));

        assertTrue(host.released.contains(TREE));
        assertEquals(0, library.locations().getJSONArray("trees").length());
    }

    private void completeOnDisk(String treePath, String content) throws Exception {
        File stored = new File(temp, "files/Kikoto/" + CODE + "/" + treePath);
        OfflineTestSupport.write(stored, content);
        library.completeFile(CODE, treePath, new OfflineRoot.Entry(CODE + "/" + treePath, null), content.length());
    }

    private File partOnDisk(String treePath, String content) throws Exception {
        File part = new File(temp, "files/Kikoto/" + CODE + "/" + treePath + ".part");
        OfflineTestSupport.write(part, content);
        library.progress(CODE, treePath, content.length());
        return part;
    }

    private void assertRefused(String code, JSONObject request) {
        try {
            library.enqueue(request);
            fail("enqueue should refuse with " + code);
        } catch (OfflineException error) {
            assertEquals(code, error.code);
        }
    }
}
