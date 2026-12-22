package com.yexca.kikoto;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertThrows;
import static org.junit.Assert.assertTrue;

import java.net.URI;
import java.util.List;

import org.junit.Test;

public class KikotoAssetRequestPolicyTest {
    private static final String SERVER = "https://server.example.invalid:8443/kikoto";
    private final KikotoAssetRequestPolicy policy = new KikotoAssetRequestPolicy(SERVER, "synthetic-token");

    @Test
    public void allowsOnlyTheContractsAssetRoutesAndReadMethods() throws Exception {
        for (String route : NativeRouteContract.paths("assets", "allowed")) {
            assertTrue(route, policy.allows(SERVER + route, "GET"));
            assertTrue(route, policy.allows(SERVER + route + "?v=revision", "HEAD"));
            assertFalse(route, policy.allows(SERVER + route, "POST"));
            assertFalse(route, policy.allows(SERVER + route, "DELETE"));
        }
        for (String route : NativeRouteContract.paths("assets", "refused")) {
            assertFalse(route, policy.allows(SERVER + route, "GET"));
        }
    }

    @Test
    public void leavesTicketedMediaStreamsToTheWebView() throws Exception {
        List<String> ticketed = NativeRouteContract.paths("mediaTickets", "allowed");
        for (String route : ticketed) {
            assertFalse(route, policy.allows(SERVER + route + "?ticket=1.payload.mac", "GET"));
            assertFalse(route, policy.allows(SERVER + route + "?v=revision&ticket=1.payload.mac", "HEAD"));
            // A stream without a ticket, or with an empty one, keeps the bearer transport.
            assertTrue(route, policy.allows(SERVER + route + "?ticket=", "GET"));
            assertTrue(route, policy.allows(SERVER + route + "?not-ticket=1.payload.mac", "GET"));
        }
        // Other resources keep the bearer transport even with a ticket.
        for (String route : NativeRouteContract.paths("assets", "allowed")) {
            if (ticketed.contains(route)) continue;
            assertTrue(route, policy.allows(SERVER + route + "?ticket=1.payload.mac", "GET"));
        }
    }

    @Test
    public void identifiesOnlyTranscodingSegmentRequests() throws Exception {
        assertTrue(policy.isHLSSegment(new URI("https://server.example.invalid:8443/kikoto/api/media/7/hls/segment-000042.ts?v=revision")));
        assertTrue(policy.isHLSSegment(new URI("https://server.example.invalid:8443/kikoto/api/media/7/hls/segment-000042.m4s?v=revision")));
        assertTrue(policy.isHLSSegment(new URI("https://server.example.invalid:8443/kikoto/api/records/assets/7/hls/init.m4s?v=revision")));
        assertFalse(policy.isHLSSegment(new URI("https://server.example.invalid:8443/kikoto/api/media/7/hls/index.m3u8?v=revision")));
        assertFalse(policy.isHLSSegment(new URI("https://server.example.invalid:8443/kikoto/api/media/7/stream")));
    }

    @Test
    public void requiresTheExactConfiguredOriginAndBasePath() throws Exception {
        assertFalse(policy.allows("http://server.example.invalid:8443/kikoto/api/media/7/stream", "GET"));
        assertFalse(policy.allows("https://server.example.invalid/kikoto/api/media/7/stream", "GET"));
        assertFalse(policy.allows("https://other.example.invalid:8443/kikoto/api/media/7/stream", "GET"));
        assertFalse(policy.allows("https://server.example.invalid:8443/kikoto-other/api/media/7/stream", "GET"));
        assertFalse(policy.allows(urlWithUserInfo(8443, "/kikoto/api/media/7/stream"), "GET"));
    }

    @Test
    public void rejectsDecodedTraversalAndEncodedRouteEscapes() {
        assertFalse(policy.allows("https://server.example.invalid:8443/kikoto/api/assets/covers/../manual/example.png", "GET"));
        assertFalse(policy.allows("https://server.example.invalid:8443/kikoto/api/assets/manual/example%2Fnested.png", "GET"));
        assertFalse(policy.allows("https://server.example.invalid:8443/kikoto/api/assets/covers/%2e%2e/example.png", "GET"));
    }

    @Test
    public void permitsOnlySameBoundaryRedirects() throws Exception {
        URI current = new URI("https://server.example.invalid:8443/kikoto/api/media/7/stream");
        assertEquals(
            new URI("https://server.example.invalid:8443/kikoto/api/media/8/stream"),
            policy.resolveRedirect(current, "/kikoto/api/media/8/stream", "GET")
        );
        assertNull(policy.resolveRedirect(current, "https://other.example.invalid/api/media/8/stream", "GET"));
        assertNull(policy.resolveRedirect(current, "/kikoto/api/works", "GET"));
    }

    @Test
    public void rejectsInvalidConfigurationAndFormatsTheBearerCredential() {
        assertEquals("Bearer synthetic-token", policy.authorizationHeader());
        assertEquals("", new KikotoAssetRequestPolicy("http://server.example.invalid", "").authorizationHeader());
        assertThrows(
            IllegalArgumentException.class,
            () -> new KikotoAssetRequestPolicy("ftp://server.example.invalid", "synthetic-token")
        );
        assertThrows(
            IllegalArgumentException.class,
            () -> new KikotoAssetRequestPolicy(urlWithUserInfo(-1, ""), "synthetic-token")
        );
    }

    private static String urlWithUserInfo(int port, String path) throws Exception {
        return new URI("https", "user", "server.example.invalid", port, path, null, null).toString();
    }
}
