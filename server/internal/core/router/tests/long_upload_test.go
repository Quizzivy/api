package router_test

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// uploadOverTheWire sends a file in two halves with a pause between them to a
// real server whose write timeout is shorter than the pause, and answers the
// response, or the error of a connection closed without one.
func uploadOverTheWire(t *testing.T, file []byte, pause, writeTimeout time.Duration) (int, string, error) {
	t.Helper()
	issuer := testIssuer(t)
	h, _ := mediaRouter(t, issuer)
	server := httptest.NewUnstartedServer(h)
	server.Config.WriteTimeout = writeTimeout
	server.Start()
	t.Cleanup(server.Close)
	token, err := issuer.Issue(teacherUser, 0)
	if err != nil {
		t.Fatal(err)
	}

	head := []byte("--qv\r\nContent-Disposition: form-data; name=\"file\"; filename=\"bai-1.mp4\"\r\n\r\n")
	tail := []byte("\r\n--qv--\r\n")
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "POST /teacher/media HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Type: multipart/form-data; boundary=qv\r\nContent-Length: %d\r\nConnection: close\r\n\r\n",
		server.Listener.Addr(), token, len(head)+len(file)+len(tail)); err != nil {
		t.Fatal(err)
	}
	half := len(file) / 2
	if _, err := conn.Write(append(append([]byte{}, head...), file[:half]...)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(pause)
	if _, err := conn.Write(append(append([]byte{}, file[half:]...), tail...)); err != nil {
		return 0, "", err
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return response.StatusCode, string(body), err
}

// TestAVideoMayTakeLongerThanTheServersWriteTimeout fails when the deadline a
// video asks for does not reach the connection through the whole chain. Audio
// keeps the server's own, which shows that the pause is long enough to tell.
func TestAVideoMayTakeLongerThanTheServersWriteTimeout(t *testing.T) {
	const pause, writeTimeout = 900 * time.Millisecond, 300 * time.Millisecond
	video, err := os.ReadFile(filepath.Join("..", "..", "..", "platform", "probe", "testdata", "lesson.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	status, body, err := uploadOverTheWire(t, video, pause, writeTimeout)
	if err != nil || status != http.StatusCreated || !strings.Contains(body, `"kind":"video"`) || !strings.Contains(body, `"mimeType":"video/mp4"`) || !strings.Contains(body, `"durationMs":12500`) {
		t.Errorf("a video slower than the write timeout: %d %s (%v), want it stored as a video", status, body, err)
	}
	if status, _, err := uploadOverTheWire(t, bytes.Repeat([]byte{0}, 4096), pause, writeTimeout); err == nil {
		t.Errorf("audio slower than the write timeout was answered %d, want the server's own deadline kept", status)
	}
}
