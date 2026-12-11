package ui

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/auth"
)

func playbackMediaFixture(t *testing.T, stub *playbackFrigateStub, cameras ...playbackCameraSeed) (*httptest.Server, *http.Client, int64, int64) {
	t.Helper()
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, cameras...)
	frigate := httptest.NewServer(stub)
	t.Cleanup(frigate.Close)
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
	})
	start := testNow.Add(-10 * time.Minute).Unix()
	return server, client, start, start + 600
}

func playbackMediaPath(start, end int64, file string) string {
	return "/ui/recordings/media/front_door/" + strconv.FormatInt(start, 10) + "/" +
		strconv.FormatInt(end, 10) + "/" + file
}

func TestPlaybackMediaRewritesAbsolutePlaylistUrisAndKeepsRelativeUris(t *testing.T) {
	stub := &playbackFrigateStub{playlist: "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\n/vod/front_door/start/100/end/200/index.m3u8?token=abc\nindex-relative.m3u8\n"}
	server, client, start, end := playbackMediaFixture(t, stub, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	status, body := getPage(t, client, server.URL+playbackMediaPath(start, end, "master.m3u8")+"?token=xyz")
	if status != http.StatusOK {
		t.Fatalf("playlist status = %d\n%s", status, body)
	}
	assertContains(t, body,
		"/ui/recordings/media/front_door/100/200/index.m3u8?token=abc",
		"index-relative.m3u8",
	)
	if strings.Contains(body, "/vod/front_door") {
		t.Fatalf("playlist leaked an upstream path:\n%s", body)
	}
	if stub.lastPath != "/vod/front_door/start/"+strconv.FormatInt(start, 10)+"/end/"+strconv.FormatInt(end, 10)+"/master.m3u8" {
		t.Fatalf("upstream path = %q", stub.lastPath)
	}
	if stub.lastQuery != "token=xyz" {
		t.Fatalf("upstream query = %q", stub.lastQuery)
	}

	response, err := client.Get(server.URL + playbackMediaPath(start, end, "index.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("playlist Cache-Control = %q", response.Header.Get("Cache-Control"))
	}
	if response.Header.Get("Content-Type") != playbackPlaylistContentType {
		t.Fatalf("playlist Content-Type = %q", response.Header.Get("Content-Type"))
	}
}

func TestPlaybackMediaServesFrigateFmp4Playlists(t *testing.T) {
	stub := &playbackFrigateStub{segmentBody: "x"}
	server, client, start, end := playbackMediaFixture(t, stub, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	base := "/vod/front_door/start/" + strconv.FormatInt(start, 10) + "/end/" + strconv.FormatInt(end, 10)
	stub.playlists = map[string]string{
		"master.m3u8": "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\n" + base + "/index-v1-a1.m3u8?token=abc\n",
		"index-v1-a1.m3u8": "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:2\n" +
			"#EXT-X-MAP:URI=\"" + base + "/init-v1-a1-x3.mp4?token=abc\"\n" +
			"#EXTINF:2.000000,\nseg-1-v1-a1-x3.m4s?token=abc\n#EXT-X-ENDLIST\n",
	}

	status, master := getPage(t, client, server.URL+playbackMediaPath(start, end, "master.m3u8"))
	if status != http.StatusOK {
		t.Fatalf("master status = %d\n%s", status, master)
	}
	if strings.Contains(master, "/vod/") {
		t.Fatalf("master leaked an upstream path:\n%s", master)
	}
	indexPath := ""
	for _, line := range strings.Split(master, "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			indexPath = strings.TrimSpace(line)
		}
	}
	if indexPath == "" {
		t.Fatalf("master has no index URI:\n%s", master)
	}
	status, index := getPage(t, client, server.URL+indexPath)
	if status != http.StatusOK {
		t.Fatalf("index status = %d\n%s", status, index)
	}
	if strings.Contains(index, "/vod/") {
		t.Fatalf("index leaked an upstream path:\n%s", index)
	}

	children := make([]string, 0, 2)
	for _, line := range strings.Split(index, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#EXT-X-MAP:") {
			match := playbackURIAttribute.FindStringSubmatch(line)
			if len(match) != 2 {
				t.Fatalf("map tag has no URI: %s", line)
			}
			children = append(children, match[1])
			continue
		}
		if !strings.HasPrefix(line, "#") {
			children = append(children, line)
		}
	}
	if len(children) != 2 {
		t.Fatalf("index children = %v, want init and segment", children)
	}
	indexURL, err := url.Parse(server.URL + indexPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, child := range children {
		reference, err := url.Parse(child)
		if err != nil {
			t.Fatal(err)
		}
		reference = indexURL.ResolveReference(reference)
		status, body := getPage(t, client, reference.String())
		if status != http.StatusOK {
			t.Fatalf("child %s status = %d\n%s", child, status, body)
		}
		if body != "x" {
			t.Fatalf("child %s body = %q", child, body)
		}
	}
	if stub.lastQuery != "token=abc" {
		t.Fatalf("child upstream query = %q", stub.lastQuery)
	}
}

func TestPlaybackMediaAcceptsTheFrigateFileFamily(t *testing.T) {
	stub := &playbackFrigateStub{playlist: "#EXTM3U\n", segmentBody: "x"}
	server, client, start, end := playbackMediaFixture(t, stub, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	for _, file := range []string{
		"master.m3u8",
		"index.m3u8",
		"index-v1.m3u8",
		"index-v1-a1.m3u8",
		"init.mp4",
		"init-v1.mp4",
		"init-v1-a1.mp4",
		"init-v1-x3.mp4",
		"init-v1-a1-x3.mp4",
		"segment-0.m4s",
		"segment-0.ts",
		"seg-1-v1.m4s",
		"seg-1-v1-a1.m4s",
		"seg-1-v1-x3.m4s",
		"seg-1-v1-a1-x3.m4s",
	} {
		t.Run(file, func(t *testing.T) {
			status, body := getPage(t, client, server.URL+playbackMediaPath(start, end, file))
			if status != http.StatusOK {
				t.Fatalf("status = %d\n%s", status, body)
			}
		})
	}
}

func TestPlaybackMediaAcceptsABoundedQueryOnMedia(t *testing.T) {
	stub := &playbackFrigateStub{segmentBody: "x"}
	server, client, start, end := playbackMediaFixture(t, stub, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	query := "token=abc%20def&authSig=eyJhbGciOiJIUzI1NiJ9.payload.signature"
	status, body := getPage(t, client, server.URL+playbackMediaPath(start, end, "seg-1-v1.m4s")+"?"+query)
	if status != http.StatusOK {
		t.Fatalf("status = %d\n%s", status, body)
	}
	if stub.lastQuery != query {
		t.Fatalf("upstream query = %q, want %q", stub.lastQuery, query)
	}
}

func TestPlaybackMediaAcceptsALongAuthSignatureValue(t *testing.T) {
	stub := &playbackFrigateStub{segmentBody: "x"}
	server, client, start, end := playbackMediaFixture(t, stub, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	token := strings.Repeat("a", 400)
	query := "authSig=" + token
	status, body := getPage(t, client, server.URL+playbackMediaPath(start, end, "seg-1-v1-a1-x3.m4s")+"?"+query)
	if status != http.StatusOK {
		t.Fatalf("status = %d\n%s", status, body)
	}
	if stub.lastQuery != query {
		t.Fatalf("upstream query = %q, want the 400-byte auth signature", stub.lastQuery)
	}
}

func TestPlaybackPlaylistRewritesUriAttributes(t *testing.T) {
	body := "#EXTM3U\n" +
		"#EXT-X-MAP:URI=\"/vod/front_door/start/100/end/200/init-v1.mp4?token=a\"\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"/vod/front_door/start/100/end/200/key-v1.bin?token=b\"\n" +
		"#EXT-X-MEDIA:TYPE=AUDIO,URI=\"/vod/front_door/start/100/end/200/index-v1-a1.m3u8?token=c\"\n" +
		"#EXTINF:2.000000,\nseg-1-v1.m4s\n"
	rewritten := rewritePlaybackPlaylist(body, "http://127.0.0.1:5000")
	for _, forbidden := range []string{"/vod/", `URI="/vod/`} {
		if strings.Contains(rewritten, forbidden) {
			t.Fatalf("rewritten playlist still contains %q:\n%s", forbidden, rewritten)
		}
	}
	assertContains(t, rewritten,
		`#EXT-X-MAP:URI="/ui/recordings/media/front_door/100/200/init-v1.mp4?token=a"`,
		`#EXT-X-KEY:METHOD=AES-128,URI="/ui/recordings/media/front_door/100/200/key-v1.bin?token=b"`,
		`#EXT-X-MEDIA:TYPE=AUDIO,URI="/ui/recordings/media/front_door/100/200/index-v1-a1.m3u8?token=c"`,
		"seg-1-v1.m4s",
	)
}

func TestPlaybackPlaylistRewritesAbsoluteSameOriginAndRejectsForeignUris(t *testing.T) {
	body := "#EXTM3U\r\n" +
		"#EXT-X-MAP:URI=\"http://127.0.0.1:5000/vod/front_door/start/100/end/200/init-v1-a1-x3.mp4?token=a#frag\"\r\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"https://foreign.example/vod/front_door/start/100/end/200/key\"\r\n" +
		"#EXT-X-MEDIA:TYPE=AUDIO,URI=\"data:text/plain,no\"\r\n" +
		"#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=1,URI=\"/vod/front_door/start/100/end/200/index-v1.m3u8?token=c\"\r\n" +
		"#EXTINF:2.000000,\r\nseg-1-v1-a1-x3.m4s\r\n"
	rewritten := rewritePlaybackPlaylist(body, "http://127.0.0.1:5000")
	assertContains(t, rewritten,
		`#EXT-X-MAP:URI="/ui/recordings/media/front_door/100/200/init-v1-a1-x3.mp4?token=a#frag"`,
		`#EXT-X-KEY:METHOD=AES-128,URI=""`,
		`#EXT-X-MEDIA:TYPE=AUDIO,URI=""`,
		`#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=1,URI="/ui/recordings/media/front_door/100/200/index-v1.m3u8?token=c"`,
		"seg-1-v1-a1-x3.m4s",
	)
	for _, forbidden := range []string{"foreign.example", "data:text", "http://127.0.0.1:5000"} {
		if strings.Contains(rewritten, forbidden) {
			t.Fatalf("rewritten playlist leaked %q:\n%s", forbidden, rewritten)
		}
	}
	if strings.Count(rewritten, "\r\n") != strings.Count(body, "\r\n") {
		t.Fatalf("rewriter changed the CRLF line count:\n%q", rewritten)
	}
	if again := rewritePlaybackPlaylist(rewritten, "http://127.0.0.1:5000"); again != rewritten {
		t.Fatalf("rewriter is not idempotent:\nfirst:  %q\nsecond: %q", rewritten, again)
	}
}

func TestPlaybackMediaValidationRejectsBadPathsAndWindows(t *testing.T) {
	stub := &playbackFrigateStub{segmentBody: "x"}
	server, client, start, end := playbackMediaFixture(t, stub, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	cases := []struct {
		name string
		path string
	}{
		{name: "unknown file", path: playbackMediaPath(start, end, "master.mp4")},
		{name: "bad segment", path: playbackMediaPath(start, end, "segment-abc.m4s")},
		{name: "control in query", path: playbackMediaPath(start, end, "segment-1.m4s") + "?token=%0d%0aX-Test:%20bad"},
		{name: "unknown query byte", path: playbackMediaPath(start, end, "segment-1.m4s") + "?token=<script>"},
		{name: "overlong query", path: playbackMediaPath(start, end, "segment-1.m4s") + "?token=" + strings.Repeat("a", playbackMediaMaxQueryBytes)},
		{name: "non numeric start", path: "/ui/recordings/media/front_door/not-an-epoch/" + strconv.FormatInt(end, 10) + "/master.m3u8"},
		{name: "reversed window", path: "/ui/recordings/media/front_door/" + strconv.FormatInt(end, 10) + "/" + strconv.FormatInt(start, 10) + "/master.m3u8"},
		{name: "too long window", path: playbackMediaPath(start, start+playbackMediaMaxWindow+1, "master.m3u8")},
		{name: "future window", path: playbackMediaPath(testNow.Add(2*time.Minute).Unix(), testNow.Add(3*time.Minute).Unix(), "master.m3u8")},
		{name: "expired window", path: playbackMediaPath(testNow.AddDate(0, 0, -15).Unix(), testNow.AddDate(0, 0, -15).Unix()+60, "master.m3u8")},
		{name: "traversal", path: "/ui/recordings/media/front_door/" + strconv.FormatInt(start, 10) + "/" + strconv.FormatInt(end, 10) + "/../master.m3u8"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			status, body := getPage(t, client, server.URL+testCase.path)
			if status != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400\n%s", status, body)
			}
			if strings.Contains(strings.ToLower(body), "<html") {
				t.Fatalf("validation answer is HTML:\n%s", body)
			}
		})
	}
}

func TestPlaybackMediaRefusesDisabledAndUnknownCamera(t *testing.T) {
	stub := &playbackFrigateStub{segmentBody: "x"}
	server, client, start, end := playbackMediaFixture(t, stub, playbackCameraSeed{ID: "front_door", Name: "Front door", Enabled: boolPtr(false)})
	status, _ := getPage(t, client, server.URL+playbackMediaPath(start, end, "master.m3u8"))
	if status != http.StatusNotFound {
		t.Fatalf("disabled camera status = %d, want 404", status)
	}
	unknown := "/ui/recordings/media/back_yard/" + strconv.FormatInt(start, 10) + "/" + strconv.FormatInt(end, 10) + "/master.m3u8"
	status, _ = getPage(t, client, server.URL+unknown)
	if status != http.StatusNotFound {
		t.Fatalf("unknown camera status = %d, want 404", status)
	}
}

func TestPlaybackMediaPassesRangeAndPartialContentHeaders(t *testing.T) {
	stub := &playbackFrigateStub{
		segmentBody:    "abcd",
		segmentStatus:  http.StatusPartialContent,
		segmentHeaders: map[string]string{"Accept-Ranges": "bytes", "Content-Range": "bytes 0-3/6"},
	}
	server, client, start, end := playbackMediaFixture(t, stub, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	status, body := getPageWithHeaders(t, client, server.URL+playbackMediaPath(start, end, "segment-1.m4s"), map[string]string{"Range": "bytes=0-3"})
	if status != http.StatusPartialContent {
		t.Fatalf("segment status = %d, want 206\n%s", status, body)
	}
	if body != "abcd" {
		t.Fatalf("segment body = %q", body)
	}
	if stub.lastRange != "bytes=0-3" {
		t.Fatalf("upstream Range = %q", stub.lastRange)
	}
	if stub.lastQuery != "" {
		t.Fatalf("segment query = %q", stub.lastQuery)
	}
	response, err := client.Get(server.URL + playbackMediaPath(start, end, "segment-1.m4s"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("segment Cache-Control = %q", response.Header.Get("Cache-Control"))
	}
	if response.Header.Get("Accept-Ranges") != "bytes" || response.Header.Get("Content-Range") != "bytes 0-3/6" {
		t.Fatalf("range headers = %v", response.Header)
	}
}

func TestPlaybackMediaMapsUpstreamMissingMediaTo404(t *testing.T) {
	for _, upstream := range []int{http.StatusBadGateway, http.StatusNotFound} {
		t.Run(strconv.Itoa(upstream), func(t *testing.T) {
			stub := &playbackFrigateStub{segmentStatus: upstream}
			server, client, start, end := playbackMediaFixture(t, stub, playbackCameraSeed{ID: "front_door", Name: "Front door"})
			status, body := getPage(t, client, server.URL+playbackMediaPath(start, end, "segment-1.m4s"))
			if status != http.StatusNotFound {
				t.Fatalf("status = %d, want 404\n%s", status, body)
			}
			if strings.Contains(strings.ToLower(body), "<html") {
				t.Fatalf("missing media answer is HTML:\n%s", body)
			}
		})
	}
}

func TestPlaybackMediaRequiresTheAdministratorSession(t *testing.T) {
	server := newAuthTestServer(t, routeTestSetupToken, auth.DefaultRateLimitPolicy())
	target := server.server.URL + "/ui/recordings/media/front_door/1/2/master.m3u8"
	status, body := getPage(t, server.client, target)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated media status = %d, want 401\n%s", status, body)
	}
	if strings.Contains(strings.ToLower(body), "<html") {
		t.Fatalf("unauthenticated media returned HTML:\n%s", body)
	}
}

func TestPlaybackMediaTargetBuildsOnlyTheFixedUpstreamPath(t *testing.T) {
	target, err := playbackMediaTarget("http://127.0.0.1:5000", "front_door", 10, 20, "master.m3u8", "token=x")
	if err != nil {
		t.Fatal(err)
	}
	if target.Host != "127.0.0.1:5000" || target.Path != "/vod/front_door/start/10/end/20/master.m3u8" || target.RawQuery != "token=x" {
		t.Fatalf("target = %s", target)
	}
	if _, err := playbackMediaTarget("://bad", "front_door", 10, 20, "master.m3u8", ""); err == nil {
		t.Fatal("invalid base URL was accepted")
	}
}
