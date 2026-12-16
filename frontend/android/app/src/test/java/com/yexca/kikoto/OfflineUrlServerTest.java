package com.yexca.kikoto;

import static com.yexca.kikoto.OfflineTestSupport.CODE;
import static com.yexca.kikoto.OfflineTestSupport.SERVER;
import static com.yexca.kikoto.OfflineTestSupport.file;
import static com.yexca.kikoto.OfflineTestSupport.request;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.Collections;
import java.util.HashMap;
import java.util.Map;

import org.junit.After;
import org.junit.Before;
import org.junit.Test;

public class OfflineUrlServerTest {
    private static final String ORIGIN = "http://localhost";
    private static final String AUDIO = "0123456789";

    private File temp;
    private OfflineLibrary library;

    @Before
    public void createLibrary() throws Exception {
        temp = Files.createTempDirectory("kikoto-offline-url").toFile();
        OfflineTestSupport.FakeHost host = new OfflineTestSupport.FakeHost(temp);
        library = new OfflineLibrary(host.offlineDirectory(), host);
        library.setLocation(OfflineTestSupport.privateLocation());
        library.setOwner(new OfflineRecord.Owner(SERVER, 1));
        library.enqueue(request(
            SERVER,
            file("mp3/01 例.mp3", "audio", 10L, 201),
            file("mp3/02.mp3", "audio", 10L, 202),
            file("mp3/01 例.vtt", "text", 4L, 203).put("parsedLyrics", "/api/media/203/text?format=lyrics")
        ));
        complete("mp3/01 例.mp3", AUDIO);
        complete("mp3/01 例.vtt", "WEBVTT");
        File parsed = new File(temp, "files/Kikoto/" + CODE + "/.kikoto/lyrics/1.json");
        OfflineTestSupport.write(parsed, "{\"cues\":[]}");
        library.completeParsedLyrics(CODE, "mp3/01 例.vtt", new OfflineRoot.Entry(CODE + "/.kikoto/lyrics/1.json", null));
    }

    @After
    public void deleteTemp() {
        OfflineTestSupport.deleteRecursively(temp);
    }

    @Test
    public void servesACompleteFileFoundByItsDecodedTreePath() throws Exception {
        OfflineUrlServer.Response response = get(fileUrl("mp3", "01 例.mp3"), null);

        assertEquals(200, response.status);
        assertEquals("audio/mpeg", response.mimeType);
        assertEquals("10", response.headers.get("Content-Length"));
        assertEquals("bytes", response.headers.get("Accept-Ranges"));
        assertEquals(AUDIO, body(response, 0));
    }

    @Test
    public void servesTheServersParsedLyricsAsJson() throws Exception {
        OfflineUrlServer.Response response = get(ORIGIN + "/_kikoto_offline/" + CODE + "/lyrics/mp3/01%20%E4%BE%8B.vtt", null);

        assertEquals(200, response.status);
        assertEquals("application/json", response.mimeType);
        assertEquals("{\"cues\":[]}", body(response, 0));
    }

    @Test
    public void anythingOutsideTheManifestsCompleteFilesIsNotFound() throws Exception {
        String base = ORIGIN + "/_kikoto_offline/" + CODE;
        String[] urls = {
            base + "/file/mp3/02.mp3",                       // still pending
            base + "/file/mp3/03.mp3",                       // not in the manifest
            base + "/file/mp3/../manifest.json",
            base + "/file/mp3/%2E%2E/manifest.json",
            base + "/file/mp3%2F01%20%E4%BE%8B.mp3",          // an encoded slash is not a separator
            base + "/file/manifest.json",
            base + "/lyrics/mp3/01%20%E4%BE%8B.mp3",          // audio has no parsed lyrics
            base + "/cover",                                 // no cover was downloaded
            base + "/cover/extra",
            base + "/other/mp3/02.mp3",
            ORIGIN + "/_kikoto_offline/RJ00000001/file/mp3/02.mp3",
        };
        for (String url : urls) {
            assertEquals(url, 404, get(url, null).status);
        }
    }

    @Test
    public void onlyGetAndHeadAreServed() throws Exception {
        assertEquals(405, OfflineUrlServer.serve(library, fileUrl("mp3", "01 例.mp3"), "POST", Collections.emptyMap()).status);

        OfflineUrlServer.Response head = OfflineUrlServer.serve(library, fileUrl("mp3", "01 例.mp3"), "HEAD", Collections.emptyMap());
        assertEquals(200, head.status);
        assertEquals("10", head.headers.get("Content-Length"));
        assertEquals(-1, head.body.read());
    }

    @Test
    public void rangeRequestsGetPartialContentFromAStreamChromiumSkipsThrough() throws Exception {
        assertRange("bytes=0-3", "bytes 0-3/10", "0123");
        assertRange("bytes=4-6", "bytes 4-6/10", "456");
        assertRange("bytes=8-", "bytes 8-9/10", "89");
        assertRange("bytes=-2", "bytes 8-9/10", "89");
        assertRange("bytes=6-99", "bytes 6-9/10", "6789");

        OfflineUrlServer.Response beyond = get(fileUrl("mp3", "01 例.mp3"), "bytes=10-");
        assertEquals(416, beyond.status);
        assertEquals("bytes */10", beyond.headers.get("Content-Range"));
    }

    @Test
    public void onlyTheWebViewsOwnOriginIsAnOfflineUrl() {
        assertTrue(OfflineUrlServer.isOfflineUrl(ORIGIN + "/_kikoto_offline/" + CODE + "/cover", ORIGIN));
        assertFalse(OfflineUrlServer.isOfflineUrl(SERVER + "/_kikoto_offline/" + CODE + "/cover", ORIGIN));
        assertFalse(OfflineUrlServer.isOfflineUrl(ORIGIN + "/" + CODE, ORIGIN));
    }

    private void assertRange(String range, String contentRange, String expected) throws Exception {
        OfflineUrlServer.Response response = get(fileUrl("mp3", "01 例.mp3"), range);
        assertEquals(range, 206, response.status);
        assertEquals(range, contentRange, response.headers.get("Content-Range"));
        assertEquals(range, Integer.toString(expected.length()), response.headers.get("Content-Length"));
        // Chromium reads available() as the resource length and skips to the range start itself.
        assertEquals(range, 10, response.body.available());
        long start = Long.parseLong(contentRange.substring("bytes ".length(), contentRange.indexOf('-')));
        assertEquals(range, expected, body(response, start));
    }

    private OfflineUrlServer.Response get(String url, String range) {
        Map<String, String> headers = new HashMap<>();
        if (range != null) headers.put("Range", range);
        return OfflineUrlServer.serve(library, url, "GET", headers);
    }

    private static String fileUrl(String... segments) throws Exception {
        StringBuilder url = new StringBuilder(ORIGIN + "/_kikoto_offline/" + CODE + "/file");
        for (String segment : segments) {
            url.append('/').append(java.net.URLEncoder.encode(segment, "UTF-8").replace("+", "%20"));
        }
        return url.toString();
    }

    private static String body(OfflineUrlServer.Response response, long skip) throws Exception {
        try (InputStream input = response.body) {
            assertEquals(skip, input.skip(skip));
            ByteArrayOutputStream output = new ByteArrayOutputStream();
            byte[] buffer = new byte[3];
            int count;
            while ((count = input.read(buffer)) >= 0) output.write(buffer, 0, count);
            return new String(output.toByteArray(), StandardCharsets.UTF_8);
        }
    }

    private void complete(String treePath, String content) throws Exception {
        OfflineTestSupport.write(new File(temp, "files/Kikoto/" + CODE + "/" + treePath), content);
        library.completeFile(CODE, treePath, new OfflineRoot.Entry(CODE + "/" + treePath, null), content.getBytes(StandardCharsets.UTF_8).length);
    }
}
