package com.yexca.kikoto;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.TreeMap;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.function.Function;

/** A loopback HTTP server that answers each request through a handler and records what it received. */
final class OfflineTestServer implements AutoCloseable {
    static final class Request {
        final String method;
        final String target;
        final Map<String, String> headers;

        Request(String method, String target, Map<String, String> headers) {
            this.method = method;
            this.target = target;
            this.headers = headers;
        }

        String header(String name) {
            return headers.get(name.toLowerCase(Locale.ROOT));
        }
    }

    static final class Reply {
        final int status;
        final Map<String, String> headers = new TreeMap<>();
        final byte[] body;
        /** Body bytes to send before closing early, or -1 to send all of them. */
        int cutAfter = -1;

        Reply(int status, byte[] body) {
            this.status = status;
            this.body = body;
        }

        Reply header(String name, String value) {
            headers.put(name, value);
            return this;
        }
    }

    final List<Request> requests = new CopyOnWriteArrayList<>();
    private final ServerSocket socket;
    private final Thread thread;
    private volatile Function<Request, Reply> handler;

    OfflineTestServer(Function<Request, Reply> handler) throws IOException {
        this.handler = handler;
        socket = new ServerSocket(0, 8, InetAddress.getByName("127.0.0.1"));
        thread = new Thread(this::serve, "kikoto-offline-test-server");
        thread.setDaemon(true);
        thread.start();
    }

    String url() {
        return "http://127.0.0.1:" + socket.getLocalPort();
    }

    void handler(Function<Request, Reply> next) {
        handler = next;
    }

    private void serve() {
        while (!socket.isClosed()) {
            try (Socket client = socket.accept()) {
                BufferedReader reader = new BufferedReader(new InputStreamReader(client.getInputStream(), StandardCharsets.ISO_8859_1));
                String line = reader.readLine();
                if (line == null) continue;
                String[] parts = line.split(" ");
                Map<String, String> headers = new TreeMap<>();
                String header;
                while ((header = reader.readLine()) != null && !header.isEmpty()) {
                    int colon = header.indexOf(':');
                    if (colon > 0) headers.put(header.substring(0, colon).trim().toLowerCase(Locale.ROOT), header.substring(colon + 1).trim());
                }
                Request request = new Request(parts[0], parts[1], headers);
                requests.add(request);
                Reply reply = handler.apply(request);
                OutputStream output = client.getOutputStream();
                StringBuilder head = new StringBuilder("HTTP/1.1 " + reply.status + " Status\r\n");
                for (Map.Entry<String, String> entry : reply.headers.entrySet()) {
                    head.append(entry.getKey()).append(": ").append(entry.getValue()).append("\r\n");
                }
                if (!reply.headers.containsKey("Content-Length")) head.append("Content-Length: ").append(reply.body.length).append("\r\n");
                head.append("Connection: close\r\n\r\n");
                output.write(head.toString().getBytes(StandardCharsets.ISO_8859_1));
                if (!"HEAD".equals(request.method)) {
                    int length = reply.cutAfter >= 0 ? Math.min(reply.cutAfter, reply.body.length) : reply.body.length;
                    output.write(reply.body, 0, length);
                }
                output.flush();
            } catch (IOException ignored) {
                // The client went away or the server closed.
            }
        }
    }

    @Override
    public void close() throws Exception {
        socket.close();
        thread.join(2_000L);
    }
}
