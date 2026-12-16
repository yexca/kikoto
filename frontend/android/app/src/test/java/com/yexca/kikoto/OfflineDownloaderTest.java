package com.yexca.kikoto;

import static com.yexca.kikoto.OfflineTestSupport.CODE;
import static com.yexca.kikoto.OfflineTestSupport.file;
import static com.yexca.kikoto.OfflineTestSupport.request;
import static com.yexca.kikoto.OfflineTestSupport.summary;
import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import java.io.File;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.Collections;
import java.util.concurrent.atomic.AtomicReference;

import org.json.JSONObject;
import org.junit.After;
import org.junit.Before;
import org.junit.Test;

public class OfflineDownloaderTest {
    private static final String TREE = "content://com.android.externalstorage.documents/tree/primary%3AExample";
    private static final byte[] AUDIO = "0123456789".getBytes(StandardCharsets.US_ASCII);

    private File temp;
    private OfflineTestServer server;
    private OfflineTestSupport.FakeHost host;
    private OfflineLibrary library;
    private final AtomicReference<byte[]> content = new AtomicReference<>(AUDIO);

    @Before
    public void start() throws Exception {
        temp = Files.createTempDirectory("kikoto-download").toFile();
        server = new OfflineTestServer(this::serveRanges);
        host = new OfflineTestSupport.FakeHost(temp);
        host.serverUrl = server.url();
        library = new OfflineLibrary(host.offlineDirectory(), host);
        library.setLocation(OfflineTestSupport.privateLocation());
        library.setOwner(new OfflineRecord.Owner(server.url(), 1));
    }

    @After
    public void stop() throws Exception {
        server.close();
        OfflineTestSupport.deleteRecursively(temp);
    }

    @Test
    public void downloadsWithTheStoredSessionAndRenamesThePartAfterTheLengthCheck() throws Exception {
        library.enqueue(request(server.url(), file("mp3/01.mp3", "audio", null, 201)));

        assertEquals(OfflineDownloader.Outcome.IDLE, run());

        File stored = new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3");
        assertArrayEquals(AUDIO, Files.readAllBytes(stored.toPath()));
        assertFalse(new File(stored.getPath() + ".part").exists());
        JSONObject work = library.work(CODE).getJSONObject("work");
        assertEquals("complete", work.getString("state"));
        assertEquals(10L, work.getJSONArray("files").getJSONObject(0).getLong("size"));
        OfflineTestServer.Request request = server.requests.get(0);
        assertEquals("/api/media/201/download", request.target);
        assertEquals("Bearer synthetic-token", request.header("authorization"));
    }

    @Test
    public void resumesThePartWhileTheServerStillHasThatVersion() throws Exception {
        library.enqueue(request(server.url(), file("mp3/01.mp3", "audio", 10L, 201)));
        interruptAfterFourBytes();
        assertEquals("waiting-network", summary(library, CODE).getString("state"));

        assertEquals(OfflineDownloader.Outcome.IDLE, run());

        OfflineTestServer.Request resume = server.requests.get(1);
        assertEquals("bytes=4-", resume.header("range"));
        assertEquals(etag(AUDIO), resume.header("if-range"));
        assertEquals(2, server.requests.size());
        assertArrayEquals(AUDIO, Files.readAllBytes(new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3").toPath()));
    }

    @Test
    public void aFileReplacedWithTheSameLengthDownloadsAgainFromTheFirstByte() throws Exception {
        library.enqueue(request(server.url(), file("mp3/01.mp3", "audio", 10L, 201)));
        interruptAfterFourBytes();
        byte[] replaced = "abcdefghij".getBytes(StandardCharsets.US_ASCII);
        content.set(replaced);

        assertEquals(OfflineDownloader.Outcome.IDLE, run());

        assertArrayEquals(replaced, Files.readAllBytes(new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3").toPath()));
        assertEquals("complete", summary(library, CODE).getString("state"));
    }

    @Test
    public void aPartWithoutAKnownVersionStartsOver() throws Exception {
        library.enqueue(request(server.url(), file("mp3/01.mp3", "audio", 10L, 201)));
        OfflineTestSupport.write(new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3.part"), "XXXX");

        run();

        assertNull(server.requests.get(0).header("range"));
        assertArrayEquals(AUDIO, Files.readAllBytes(new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3").toPath()));
    }

    @Test
    public void aResumeAnsweredForAnotherVersionStartsOver() throws Exception {
        library.enqueue(request(server.url(), file("mp3/01.mp3", "audio", 10L, 201)));
        interruptAfterFourBytes();
        byte[] changed = "abcdefghijkl".getBytes(StandardCharsets.US_ASCII);
        content.set(changed);
        // A server that ignores If-Range still names the new version.
        server.handler(request -> serveRanges(new OfflineTestServer.Request(request.method, request.target, withoutIfRange(request))));

        assertEquals(OfflineDownloader.Outcome.IDLE, run());

        assertEquals("bytes=4-", server.requests.get(1).header("range"));
        assertNull(server.requests.get(2).header("range"));
        assertArrayEquals(changed, Files.readAllBytes(new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3").toPath()));
    }

    private static java.util.Map<String, String> withoutIfRange(OfflineTestServer.Request request) {
        java.util.Map<String, String> headers = new java.util.TreeMap<>(request.headers);
        headers.remove("if-range");
        return headers;
    }

    @Test
    public void aServerErrorFailsThatFileAndTheOthersStillDownload() throws Exception {
        library.enqueue(request(
            server.url(),
            file("mp3/01.mp3", "audio", 10L, 201),
            file("mp3/02.mp3", "audio", 10L, 202)
        ));
        server.handler(request -> request.target.contains("/201/")
            ? new OfflineTestServer.Reply(404, new byte[0])
            : serveRanges(request));

        run();

        JSONObject work = library.work(CODE).getJSONObject("work");
        assertEquals("failed", work.getString("state"));
        assertEquals("http", work.getString("error"));
        assertEquals("failed", work.getJSONArray("files").getJSONObject(0).getString("state"));
        assertEquals("complete", work.getJSONArray("files").getJSONObject(1).getString("state"));
    }

    @Test
    public void aDownloadThatNoLongerFitsStopsWithInsufficientSpace() throws Exception {
        OfflineTestSupport.FakeTreeRoot tree = host.addTree(TREE);
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));
        library.enqueue(request(server.url(), file("mp3/01.mp3", "audio", null, 201)));
        tree.free = 1024L;

        run();

        JSONObject summary = summary(library, CODE);
        assertEquals("failed", summary.getString("state"));
        assertEquals("insufficient-space", summary.getString("error"));
    }

    @Test
    public void aReplacedFileThatNoLongerFitsStartsOverOnceThereIsSpace() throws Exception {
        OfflineTestSupport.FakeTreeRoot tree = host.addTree(TREE);
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));
        library.enqueue(request(server.url(), file("mp3/01.mp3", "audio", 10L, 201)));
        interruptAfterFourBytes(new File(tree.base, CODE + "/mp3/01.mp3.part"));
        byte[] replaced = "abcdefghij".getBytes(StandardCharsets.US_ASCII);
        content.set(replaced);
        tree.free = 1024L;

        run();
        assertEquals("insufficient-space", summary(library, CODE).getString("error"));

        tree.free = null;
        library.resume(CODE);
        assertEquals(OfflineDownloader.Outcome.IDLE, run());

        assertArrayEquals(replaced, Files.readAllBytes(new File(tree.base, CODE + "/mp3/01.mp3").toPath()));
        assertEquals("complete", summary(library, CODE).getString("state"));
    }

    @Test
    public void offlineModeTurnedOnByHandMakesNoRequestAndQueuedDownloadsWait() throws Exception {
        library.enqueue(request(server.url(), file("mp3/01.mp3", "audio", 10L, 201)));
        library.setOptions(null, null, true, null);

        assertEquals(OfflineDownloader.Outcome.IDLE, run());

        assertTrue(server.requests.isEmpty());
        assertEquals("offline-mode", summary(library, CODE).getString("state"));
        // The setting survives a restart.
        assertTrue(new OfflineLibrary(host.offlineDirectory(), host).manualOffline());

        library.setOptions(null, null, false, null);
        assertEquals("queued", summary(library, CODE).getString("state"));
        assertEquals(OfflineDownloader.Outcome.IDLE, run());
        assertEquals("complete", summary(library, CODE).getString("state"));
    }

    @Test
    public void nothingDownloadsWhileAnotherAccountIsSignedIn() throws Exception {
        library.enqueue(request(server.url(), file("mp3/01.mp3", "audio", 10L, 201)));
        library.setOwner(new OfflineRecord.Owner(server.url(), 2));

        assertEquals(OfflineDownloader.Outcome.IDLE, run());

        assertTrue(server.requests.isEmpty());
        assertEquals("needs-login", summary(library, CODE).getString("state"));
    }

    @Test
    public void aDocumentTreeKeepsTheUriItsRenameReturned() throws Exception {
        OfflineTestSupport.FakeTreeRoot tree = host.addTree(TREE);
        library.setLocation(new JSONObject().put("kind", "tree").put("uri", TREE).put("label", "Example"));
        library.enqueue(request(server.url(), file("mp3/01 example.mp3", "audio", 10L, 201)));

        run();

        String manifest = OfflineTestSupport.read(new File(tree.base, CODE + "/manifest.json"));
        OfflineManifest parsed = OfflineManifest.parse(manifest);
        String uri = parsed.file("mp3/01 example.mp3").documentUri;
        assertEquals(CODE + "/mp3/01 example.mp3", tree.pathsByUri.get(uri));
        // The offline URL opens the file through that URI.
        OfflineUrlServer.Response response = OfflineUrlServer.serve(
            library,
            "http://localhost/_kikoto_offline/" + CODE + "/file/mp3/01%20example.mp3",
            "GET",
            Collections.emptyMap()
        );
        assertEquals(200, response.status);
        try (InputStream body = response.body) {
            byte[] read = new byte[10];
            assertEquals(10, body.read(read));
            assertArrayEquals(AUDIO, read);
        }
        assertNotNull(tree.find(CODE, "mp3"));
        assertNotNull(tree.find("", ".nomedia"));
    }

    private OfflineDownloader.Outcome run() {
        return new OfflineDownloader(library).run(() -> false, code -> { });
    }

    /** Answers like the server's file route: a strong ETag per content, and a Range honoured only while If-Range still names it. */
    private OfflineTestServer.Reply serveRanges(OfflineTestServer.Request request) {
        byte[] body = content.get();
        String etag = etag(body);
        String range = request.header("range");
        String ifRange = request.header("if-range");
        if (range == null || (ifRange != null && !ifRange.equals(etag))) {
            return new OfflineTestServer.Reply(200, body).header("Content-Type", "audio/mpeg").header("ETag", etag);
        }
        int start = Integer.parseInt(range.substring("bytes=".length(), range.length() - 1));
        byte[] rest = new byte[body.length - start];
        System.arraycopy(body, start, rest, 0, rest.length);
        return new OfflineTestServer.Reply(206, rest)
            .header("Content-Type", "audio/mpeg")
            .header("ETag", etag)
            .header("Content-Range", "bytes " + start + "-" + (body.length - 1) + "/" + body.length);
    }

    private static String etag(byte[] body) {
        return "\"v-" + Integer.toHexString(java.util.Arrays.hashCode(body)) + "\"";
    }

    /** Runs once with the connection cut after four bytes, leaving a part the library knows the version of. */
    private void interruptAfterFourBytes() {
        interruptAfterFourBytes(new File(temp, "files/Kikoto/" + CODE + "/mp3/01.mp3.part"));
    }

    private void interruptAfterFourBytes(File part) {
        server.handler(request -> {
            OfflineTestServer.Reply reply = serveRanges(request);
            reply.cutAfter = 4;
            return reply;
        });
        assertEquals(OfflineDownloader.Outcome.RETRY, run());
        server.handler(this::serveRanges);
        assertEquals(4, part.length());
    }
}
