package render

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"bittern.invalid/agent/internal/config"
)

func TestRendererWritesTwoStreamsFromProfiles(t *testing.T) {
	files := loadRenderFixture(t, "tests/render/profiles/appliance.yaml")
	configFile := fileNamed(t, files, "frigate/config.yml")
	composeFile := fileNamed(t, files, "compose/compose.yaml")

	var document frigateConfigFile
	if err := yaml.Unmarshal([]byte(configFile), &document); err != nil {
		t.Fatalf("generated Frigate config is not valid YAML: %v", err)
	}
	var compose map[string]any
	if err := yaml.Unmarshal([]byte(composeFile), &compose); err != nil {
		t.Fatalf("generated compose file is not valid YAML: %v", err)
	}

	const mainSource = "{FRIGATE_CAMERA_DRIVEWAY_RTSP_URL}"
	const subSource = "{FRIGATE_CAMERA_DRIVEWAY_SUB_RTSP_URL}"
	if got := document.Go2RTC.Streams["driveway_main"]; got != mainSource {
		t.Fatalf("driveway_main source = %q, want %q", got, mainSource)
	}
	if got := document.Go2RTC.Streams["driveway_sub"]; got != subSource {
		t.Fatalf("driveway_sub source = %q, want %q", got, subSource)
	}
	if len(document.Go2RTC.Streams) != 4 {
		t.Fatalf("go2rtc streams = %#v, want two keys for each of two cameras", document.Go2RTC.Streams)
	}
	driveway := document.Cameras["driveway"]
	if got := driveway.Live.Streams["Main stream"]; got != "driveway_main" {
		t.Fatalf("main live mapping = %q", got)
	}
	if got := driveway.Live.Streams["Sub stream"]; got != "driveway_sub" {
		t.Fatalf("sub live mapping = %q", got)
	}
	if len(driveway.FFmpeg.Inputs) != 2 {
		t.Fatalf("ffmpeg inputs = %+v, want separate record and detect inputs", driveway.FFmpeg.Inputs)
	}
	recordInput := driveway.FFmpeg.Inputs[0]
	if recordInput.Path != mainSource || len(recordInput.Roles) != 1 || recordInput.Roles[0] != "record" {
		t.Fatalf("record input = %+v, want the main profile path with only the record role", recordInput)
	}
	detectInput := driveway.FFmpeg.Inputs[1]
	if detectInput.Path != subSource || len(detectInput.Roles) != 1 || detectInput.Roles[0] != "detect" {
		t.Fatalf("detect input = %+v, want the distinct sub profile path with only the detect role", detectInput)
	}
}

func TestRendererWritesOnePathWithoutProfiles(t *testing.T) {
	files := loadRenderFixture(t, "tests/render/profiles/appliance.yaml")
	configFile := fileNamed(t, files, "frigate/config.yml")

	var document frigateConfigFile
	if err := yaml.Unmarshal([]byte(configFile), &document); err != nil {
		t.Fatalf("generated Frigate config is not valid YAML: %v", err)
	}
	const source = "{FRIGATE_CAMERA_SIDE_GATE_RTSP_URL}"
	if got := document.Go2RTC.Streams["side_gate_main"]; got != source {
		t.Fatalf("side_gate_main source = %q, want %q", got, source)
	}
	if got := document.Go2RTC.Streams["side_gate_sub"]; got != source {
		t.Fatalf("side_gate_sub source = %q, want %q", got, source)
	}
	sideGate := document.Cameras["side_gate"]
	if sideGate.Live.Streams["Main stream"] != "side_gate_main" ||
		sideGate.Live.Streams["Sub stream"] != "side_gate_sub" {
		t.Fatalf("live mappings = %#v, want both friendly names", sideGate.Live.Streams)
	}
	if len(sideGate.FFmpeg.Inputs) != 2 {
		t.Fatalf("ffmpeg inputs = %+v, want separate record and detect inputs", sideGate.FFmpeg.Inputs)
	}
	for _, input := range sideGate.FFmpeg.Inputs {
		if input.Path != source {
			t.Fatalf("ffmpeg input = %+v, want the camera path on both inputs", input)
		}
	}
	if got := sideGate.FFmpeg.Inputs[0].Roles; len(got) != 1 || got[0] != "record" {
		t.Fatalf("record roles = %v, want only record", got)
	}
	if got := sideGate.FFmpeg.Inputs[1].Roles; len(got) != 1 || got[0] != "detect" {
		t.Fatalf("detect roles = %v, want only detect", got)
	}
}

func TestRendererIsolatesRecordFromDetect(t *testing.T) {
	files := loadRenderFixture(t, "tests/render/profiles/appliance.yaml")
	configFile := fileNamed(t, files, "frigate/config.yml")

	var document frigateConfigFile
	if err := yaml.Unmarshal([]byte(configFile), &document); err != nil {
		t.Fatalf("generated Frigate config is not valid YAML: %v", err)
	}

	driveway := document.Cameras["driveway"]
	if len(driveway.FFmpeg.Inputs) != 2 {
		t.Fatalf("driveway inputs = %+v, want separate record and detect inputs", driveway.FFmpeg.Inputs)
	}
	record := driveway.FFmpeg.Inputs[0]
	detect := driveway.FFmpeg.Inputs[1]
	if record.Path != "{FRIGATE_CAMERA_DRIVEWAY_RTSP_URL}" ||
		len(record.Roles) != 1 || record.Roles[0] != "record" {
		t.Fatalf("record input = %+v, want main path with only record", record)
	}
	if detect.Path != "{FRIGATE_CAMERA_DRIVEWAY_SUB_RTSP_URL}" ||
		len(detect.Roles) != 1 || detect.Roles[0] != "detect" {
		t.Fatalf("detect input = %+v, want distinct sub path with only detect", detect)
	}

	sideGate := document.Cameras["side_gate"]
	if len(sideGate.FFmpeg.Inputs) != 2 {
		t.Fatalf("side_gate inputs = %+v, want separate record and detect inputs", sideGate.FFmpeg.Inputs)
	}
	if sideGate.FFmpeg.Inputs[0].Path != "{FRIGATE_CAMERA_SIDE_GATE_RTSP_URL}" ||
		len(sideGate.FFmpeg.Inputs[0].Roles) != 1 || sideGate.FFmpeg.Inputs[0].Roles[0] != "record" {
		t.Fatalf("side_gate record input = %+v", sideGate.FFmpeg.Inputs[0])
	}
	if sideGate.FFmpeg.Inputs[1].Path != "{FRIGATE_CAMERA_SIDE_GATE_RTSP_URL}" ||
		len(sideGate.FFmpeg.Inputs[1].Roles) != 1 || sideGate.FFmpeg.Inputs[1].Roles[0] != "detect" {
		t.Fatalf("side_gate detect input = %+v, want main path with only detect", sideGate.FFmpeg.Inputs[1])
	}
}

func TestLiveStreamResolvesEachQuality(t *testing.T) {
	camera := config.Camera{
		ID:      "driveway",
		Address: "10.77.0.20",
		Profiles: &config.CameraProfiles{
			Main: &config.CameraProfile{ProfileToken: "Profile_1", RTSPPath: "/main"},
			Sub:  &config.CameraProfile{ProfileToken: "Profile_2", RTSPPath: "/sub"},
		},
	}
	main, ok := ResolveLiveStream(camera, "main")
	if !ok || main.Key != "driveway_main" || main.Source != "rtsp://10.77.0.20:554/main" {
		t.Fatalf("main resolution = %+v ok=%v", main, ok)
	}
	sub, ok := ResolveLiveStream(camera, "sub")
	if !ok || sub.Key != "driveway_sub" || sub.Source != "rtsp://10.77.0.20:554/sub" {
		t.Fatalf("sub resolution = %+v ok=%v", sub, ok)
	}
}

func TestLiveStreamResolvesSubWithoutProfileToMain(t *testing.T) {
	camera := config.Camera{ID: "side_gate", Address: "10.77.0.21", RTSPPath: stringPointer("/stream1")}
	for _, quality := range []string{"main", "sub"} {
		stream, ok := ResolveLiveStream(camera, quality)
		if !ok || stream.Key != "side_gate_main" {
			t.Fatalf("%s resolution = %+v ok=%v, want the main stream", quality, stream, ok)
		}
	}
}

func TestLiveStreamRefusesUnknownQuality(t *testing.T) {
	camera := config.Camera{ID: "front_door", Address: "10.77.0.20"}
	for _, quality := range []string{"", "side", "main_sub", "../main", "Main"} {
		if stream, ok := ResolveLiveStream(camera, quality); ok {
			t.Fatalf("quality %q resolved to %+v, want a refusal", quality, stream)
		}
	}
}

func TestLiveStreamsUseTheMainPathWhenSubIsAbsent(t *testing.T) {
	camera := config.Camera{
		ID:       "front_door",
		Address:  "10.77.0.23",
		RTSPPath: stringPointer("/stream1"),
		Profiles: &config.CameraProfiles{
			Main: &config.CameraProfile{ProfileToken: "Profile_1", RTSPPath: "/main"},
		},
	}
	streams := LiveStreams(camera)
	if len(streams) != 2 {
		t.Fatalf("streams = %d, want 2 keys", len(streams))
	}
	if streams[0].Source != "rtsp://10.77.0.23:554/main" || streams[1].Source != streams[0].Source {
		t.Fatalf("streams = %+v, want the main profile path under both keys", streams)
	}
	if streams[0].Key != "front_door_main" || streams[1].Key != "front_door_sub" {
		t.Fatalf("keys = %q and %q, want both go2rtc keys", streams[0].Key, streams[1].Key)
	}
}

func TestDistinctLiveQualities(t *testing.T) {
	cases := []struct {
		name   string
		camera config.Camera
		want   []string
	}{
		{
			name: "two profiles",
			camera: config.Camera{ID: "driveway", Address: "10.77.0.20", Profiles: &config.CameraProfiles{
				Main: &config.CameraProfile{ProfileToken: "1", RTSPPath: "/main"},
				Sub:  &config.CameraProfile{ProfileToken: "2", RTSPPath: "/sub"},
			}},
			want: []string{"main", "sub"},
		},
		{
			name:   "no profiles",
			camera: config.Camera{ID: "side_gate", Address: "10.77.0.21"},
			want:   []string{"main"},
		},
		{
			name: "main profile without a sub profile",
			camera: config.Camera{ID: "front_door", Address: "10.77.0.23", Profiles: &config.CameraProfiles{
				Main: &config.CameraProfile{ProfileToken: "1", RTSPPath: "/main"},
			}},
			want: []string{"main"},
		},
		{
			name: "one path under both names",
			camera: config.Camera{ID: "garden", Address: "10.77.0.22", Profiles: &config.CameraProfiles{
				Main: &config.CameraProfile{ProfileToken: "1", RTSPPath: "/stream1"},
				Sub:  &config.CameraProfile{ProfileToken: "2", RTSPPath: "/stream1"},
			}},
			want: []string{"main"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := DistinctLiveQualities(testCase.camera)
			if strings.Join(got, ",") != strings.Join(testCase.want, ",") {
				t.Fatalf("distinct qualities = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestRendererDirectSourceWithoutCredentials(t *testing.T) {
	camera := config.Camera{ID: "gate", Address: "10.77.0.30", RTSPPath: stringPointer("/stream1")}
	streams := LiveStreams(camera)
	if len(streams) != 2 {
		t.Fatalf("streams = %+v", streams)
	}
	const want = "rtsp://10.77.0.30:554/stream1"
	for _, stream := range streams {
		if stream.Source != want {
			t.Fatalf("%s source = %q, want %q", stream.Key, stream.Source, want)
		}
	}
}

func stringPointer(value string) *string { return &value }

func TestManualSubProfileRendersDistinctSubStream(t *testing.T) {
	camera := config.Camera{
		ID:       "front_door",
		Address:  "10.77.0.20",
		RTSPPath: stringPointer("/cam/realmonitor?channel=1&subtype=0"),
		Profiles: &config.CameraProfiles{
			Sub: &config.CameraProfile{
				ProfileToken: "manual-sub",
				RTSPPath:     "/cam/realmonitor?channel=1&subtype=1",
			},
		},
	}
	streams := LiveStreams(camera)
	if len(streams) != 2 {
		t.Fatalf("streams = %+v", streams)
	}
	if streams[0].Source != "rtsp://10.77.0.20:554/cam/realmonitor?channel=1&subtype=0" {
		t.Fatalf("main source = %q", streams[0].Source)
	}
	if streams[1].Source != "rtsp://10.77.0.20:554/cam/realmonitor?channel=1&subtype=1" {
		t.Fatalf("sub source = %q", streams[1].Source)
	}
	qualities := DistinctLiveQualities(camera)
	if len(qualities) != 2 || qualities[0] != "main" || qualities[1] != "sub" {
		t.Fatalf("distinct qualities = %v", qualities)
	}
}
