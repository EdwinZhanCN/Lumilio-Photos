package ffmpeg

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/proc"
)

func dl() wait.Deadline {
	return wait.Cleanup.Start(clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
}

func TestScaleFilterAndBitratesTable(t *testing.T) {
	for _, c := range []struct {
		sw, sh, tw, th int
		want           string
	}{
		{1920, 1080, 1920, 1080, "scale=-2:1080"},
		{1080, 1920, 1080, 1920, "scale=1080:-2"},
		{1000, 1000, 640, 480, "scale=-2:480"},
	} {
		if got := ScaleFilter(c.sw, c.sh, c.tw, c.th); got != c.want {
			t.Errorf("ScaleFilter%v = %s", c, got)
		}
	}
	for _, c := range []struct {
		w, h     int
		max, buf string
	}{
		{1920, 1080, "6912k", "13824k"},
		{640, 360, "2000k", "4000k"},
		{0, 0, "2000k", "4000k"},
		{3840, 2160, "27648k", "55296k"},
	} {
		if m, b := Bitrates(c.w, c.h); m != c.max || b != c.buf {
			t.Errorf("Bitrates(%d,%d) = %s %s", c.w, c.h, m, b)
		}
	}
}

func TestThumbnailTimeTable(t *testing.T) {
	for d, want := range map[float64]string{0: "00:00:01", -1: "00:00:01", 5: "00:00:00", 9.9: "00:00:00", 10: "00:00:01", 600: "00:00:01"} {
		if got := ThumbnailTime(d); got != want {
			t.Errorf("ThumbnailTime(%v) = %s, want %s", d, got, want)
		}
	}
}

func TestResolveAccelTable(t *testing.T) {
	cases := []struct {
		mode, goos string
		node       bool
		want       Accel
	}{
		{"auto", "darwin", false, AccelVideoToolbox},
		{"AUTO", "darwin", true, AccelVideoToolbox},
		{" auto ", "linux", true, AccelVAAPI},
		{"auto", "linux", false, AccelNone},
		{"nvenc", "linux", true, AccelNVENC},
		{" QSV ", "darwin", false, AccelQSV},
		{"none", "linux", true, AccelNone},
		{"", "linux", true, ""},
	}
	for _, c := range cases {
		if got := ResolveAccel(c.mode, c.goos, c.node); got != c.want {
			t.Errorf("ResolveAccel(%q,%s,%v) = %q, want %q", c.mode, c.goos, c.node, got, c.want)
		}
	}
}

func TestTranscodeVideoArgsPerEncoder(t *testing.T) {
	o := Options{}
	tail := "-pix_fmt yuv420p -c:a aac -b:a 128k -movflags +faststart -avoid_negative_ts make_zero"
	cases := []struct {
		accel Accel
		want  string
	}{
		{AccelVAAPI, "-vaapi_device /dev/dri/renderD128 -hwaccel vaapi -hwaccel_output_format vaapi -i IN -map 0:v:0 -map 0:a? -vf scale_vaapi=-2:1080 -c:v h264_vaapi -qp 23 -maxrate 6912k -bufsize 13824k " + tail + " -f mp4 -y OUT"},
		{AccelNVENC, "-i IN -map 0:v:0 -map 0:a? -c:v h264_nvenc -preset p4 -qp 23 -maxrate 6912k -bufsize 13824k -vf scale=-2:1080 " + tail + " -f mp4 -y OUT"},
		{AccelQSV, "-i IN -map 0:v:0 -map 0:a? -c:v h264_qsv -global_quality 23 -maxrate 6912k -bufsize 13824k -vf scale=-2:1080 " + tail + " -f mp4 -y OUT"},
		{AccelVideoToolbox, "-i IN -map 0:v:0 -map 0:a? -c:v h264_videotoolbox -realtime 0 -maxrate 6912k -bufsize 13824k -vf scale=-2:1080 " + tail + " -f mp4 -y OUT"},
		{AccelNone, "-i IN -map 0:v:0 -map 0:a? -c:v libx264 -preset veryfast -crf 23 -maxrate 6912k -bufsize 13824k -vf scale=-2:1080 " + tail + " -threads 1 -f mp4 -y OUT"},
		{"", "-i IN -map 0:v:0 -map 0:a? -c:v libx264 -preset veryfast -crf 23 -maxrate 6912k -bufsize 13824k -vf scale=-2:1080 " + tail + " -threads 1 -f mp4 -y OUT"},
	}
	for _, c := range cases {
		got, err := o.TranscodeVideoArgs("IN", "OUT", "scale=-2:1080", 1920, 1080, c.accel)
		if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("%q:\n got %v (%v)\nwant %s", c.accel, strings.Join(got, " "), err, c.want)
		}
	}
	got, _ := Options{Threads: 4, SoftwarePreset: "slow"}.TranscodeVideoArgs("IN", "OUT", "scale=-2:720", 1280, 720, AccelNone)
	j := strings.Join(got, " ")
	if !strings.Contains(j, "-preset slow") || !strings.Contains(j, "-threads 4 -f mp4") {
		t.Errorf("threads/preset: %s", j)
	}
}

func TestOtherArgs(t *testing.T) {
	o := Options{Threads: 2}
	frame, _ := o.VideoFrameArgs("V", "O.jpg", "00:00:01", AccelVAAPI)
	if want := "-hwaccel vaapi -vaapi_device /dev/dri/renderD128 -ss 00:00:01 -i V -vframes 1 -q:v 2 -vf scale='min(1920,iw)':'min(1080,ih)':force_original_aspect_ratio=decrease -threads 2 -f mjpeg -y O.jpg"; strings.Join(frame, " ") != want {
		t.Errorf("frame: %s", strings.Join(frame, " "))
	}
	for accel, hw := range map[Accel]string{AccelVideoToolbox: "-hwaccel videotoolbox", AccelNVENC: "-hwaccel cuda", AccelQSV: "-hwaccel qsv"} {
		a, _ := o.VideoFrameArgs("V", "O", "00:00:01", accel)
		if !strings.HasPrefix(strings.Join(a, " "), hw+" -ss") {
			t.Errorf("%s: %v", accel, a)
		}
	}
	if a, _ := o.VideoFrameArgs("V", "O", "t", AccelNone); a[0] != "-ss" {
		t.Errorf("software frame: %v", a)
	}
	for _, c := range []struct {
		br, ch int
		want   string
	}{
		{0, 0, "-i A -c:a libmp3lame -b:a 192k -q:a 2 -ar 44100 -ac 2 -threads 2 -f mp3 -y O.mp3"},
		{128000, 1, "-i A -c:a libmp3lame -b:a 128k -q:a 2 -ar 44100 -ac 1 -threads 2 -f mp3 -y O.mp3"},
		{192000, 6, "-i A -c:a libmp3lame -b:a 192k -q:a 2 -ar 44100 -ac 2 -threads 2 -f mp3 -y O.mp3"},
	} {
		a, _ := o.AudioTranscodeArgs("A", "O.mp3", c.br, c.ch)
		if strings.Join(a, " ") != c.want {
			t.Errorf("audio %v: %s", c, strings.Join(a, " "))
		}
	}
	w, _ := WaveformArgs("A", "W.png")
	if strings.Join(w, " ") != "-i A -filter_complex showwavespic=s=1200x200:colors=0x3b82f6[v] -map [v] -frames:v 1 -f image2 -y W.png" {
		t.Errorf("waveform: %v", w)
	}
	art, _ := o.ArtworkArgs("A")
	if strings.Join(art, " ") != "-v error -nostdin -threads 2 -i A -map 0:v:0? -an -frames:v 1 -vf scale=1024:1024:force_original_aspect_ratio=decrease -threads 2 -f image2pipe -c:v png pipe:1" {
		t.Errorf("artwork: %v", art)
	}
	p, _ := ProbeArgs("V", "v:0")
	if strings.Join(p, " ") != "-v quiet -print_format json -show_format -show_streams -select_streams v:0 V" {
		t.Errorf("probe: %v", p)
	}
}

func TestPathsAreRefused(t *testing.T) {
	o := Options{}
	bad := []string{"", "-i", "-y"}
	for _, p := range bad {
		if _, err := o.TranscodeVideoArgs(p, "O", "scale=-2:1", 1, 1, AccelNone); !errors.Is(err, ErrBadRequest) {
			t.Errorf("in %q: %v", p, err)
		}
		if _, err := o.TranscodeVideoArgs("I", p, "scale=-2:1", 1, 1, AccelNone); !errors.Is(err, ErrBadRequest) {
			t.Errorf("out %q: %v", p, err)
		}
		if _, err := o.VideoFrameArgs(p, "O", "t", AccelNone); !errors.Is(err, ErrBadRequest) {
			t.Errorf("frame %q: %v", p, err)
		}
		if _, err := o.AudioTranscodeArgs("I", p, 0, 0); !errors.Is(err, ErrBadRequest) {
			t.Errorf("audio %q: %v", p, err)
		}
		if _, err := WaveformArgs(p, "O"); !errors.Is(err, ErrBadRequest) {
			t.Errorf("waveform %q: %v", p, err)
		}
		if _, err := o.ArtworkArgs(p); !errors.Is(err, ErrBadRequest) {
			t.Errorf("artwork %q: %v", p, err)
		}
		if _, err := ProbeArgs(p, "v:0"); !errors.Is(err, ErrBadRequest) {
			t.Errorf("probe %q: %v", p, err)
		}
	}
	if _, err := o.TranscodeVideoArgs("I", "O", "crop=1:1", 1, 1, AccelNone); !errors.Is(err, ErrBadRequest) {
		t.Errorf("scale filter: %v", err)
	}
}

func TestParseVideoProbeTable(t *testing.T) {
	cases := []struct {
		name, in string
		want     VideoInfo
		wantErr  bool
	}{
		{"stream wins", `{"streams":[{"width":1920,"height":1080,"codec_name":"h264","r_frame_rate":"30000/1001","duration":"12.5","bit_rate":"4000000"}],"format":{"format_name":"mov,mp4","duration":"13","bit_rate":"4200000"}}`,
			VideoInfo{1920, 1080, "h264", "mov,mp4", 30000.0 / 1001, 12.5, 4000000}, false},
		{"container fills", `{"streams":[{"width":10,"height":20,"codec_name":"vp9","r_frame_rate":"25/1","duration":"N/A","bit_rate":"N/A"}],"format":{"format_name":"webm","duration":"7.25","bit_rate":"900"}}`,
			VideoInfo{10, 20, "vp9", "webm", 25, 7.25, 900}, false},
		{"zero denominator", `{"streams":[{"r_frame_rate":"0/0"}],"format":{}}`, VideoInfo{}, false},
		{"no streams", `{"streams":[],"format":{"format_name":"x","duration":"1","bit_rate":"2"}}`, VideoInfo{Format: "x", Duration: 1, Bitrate: 2}, false},
		{"not json", `nope`, VideoInfo{}, true},
		{"empty", ``, VideoInfo{}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseVideoProbe([]byte(c.in))
			if (err != nil) != c.wantErr || (err == nil && got != c.want) {
				t.Fatalf("got %+v, %v want %+v", got, err, c.want)
			}
		})
	}
}

func TestParseAudioProbeTable(t *testing.T) {
	got, err := ParseAudioProbe([]byte(`{"streams":[{"sample_rate":"44100","channels":2,"codec_name":"mp3","bit_rate":"N/A"}],"format":{"format_name":"mp3","duration":"200.5","bit_rate":"192000"}}`))
	want := AudioInfo{44100, 2, "mp3", "mp3", 200.5, 192000}
	if err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := ParseAudioProbe([]byte(`[`)); err == nil {
		t.Fatal("bad json accepted")
	}
}

// fakeTools makes Tools over shell scripts standing for ffmpeg and ffprobe.
func fakeTools(t *testing.T, ffmpegBody, ffprobeBody string) (*Tools, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		text := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$0.args\"\n" + body + "\n"
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ff, fp := write("ffmpeg", ffmpegBody), write("ffprobe", ffprobeBody)
	progs, err := proc.NewPrograms(proc.Commands{Exiftool: "exiftool", FFmpeg: ff, FFprobe: fp})
	if err != nil {
		t.Fatal(err)
	}
	tools, err := New(progs.FFmpeg, progs.FFprobe, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return tools, dir
}

func TestRunsThroughProc(t *testing.T) {
	probeJSON := `{"streams":[{"width":64,"height":48,"codec_name":"h264","r_frame_rate":"25/1","duration":"1.5","bit_rate":"1000"}],"format":{"format_name":"mp4"}}`
	tools, dir := fakeTools(t, `true`, `printf '%s' '`+probeJSON+`'`)
	info, err := ProbeVideo(dl(), tools, "/m/v.mp4")
	if err != nil || info.Width != 64 || info.Codec != "h264" || info.Duration != 1.5 {
		t.Fatalf("probe: %+v, %v", info, err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "ffprobe.args"))
	if string(args) != "-v\nquiet\n-print_format\njson\n-show_format\n-show_streams\n-select_streams\nv:0\n/m/v.mp4\n" {
		t.Fatalf("ffprobe args: %q", args)
	}
	if _, err := ProbeAudio(dl(), tools, "/m/a.mp3"); err != nil {
		t.Fatal(err)
	}
	if err := TranscodeVideo(dl(), tools, "/m/v.mp4", "/t/o.mp4", "scale=-2:48", 64, 48, AccelNone); err != nil {
		t.Fatal(err)
	}
	if err := VideoFrame(dl(), tools, "/m/v.mp4", "/t/o.jpg", "00:00:01", AccelNone); err != nil {
		t.Fatal(err)
	}
	if err := TranscodeAudio(dl(), tools, "/m/a.flac", "/t/o.mp3", 0, 2); err != nil {
		t.Fatal(err)
	}
	if err := Waveform(dl(), tools, "/m/a.flac", "/t/w.png"); err != nil {
		t.Fatal(err)
	}
}

func TestRunFailures(t *testing.T) {
	tools, _ := fakeTools(t, `echo bad >&2; exit 1`, `printf 'not json'`)
	if err := TranscodeVideo(dl(), tools, "/i", "/o", "scale=-2:1", 1, 1, AccelNone); !errors.Is(err, proc.ErrExit) {
		t.Fatalf("exit: %v", err)
	}
	if err := Waveform(dl(), tools, "/i", "/o"); !errors.Is(err, proc.ErrExit) {
		t.Fatalf("waveform: %v", err)
	}
	if _, err := ProbeVideo(dl(), tools, "/i"); !errors.Is(err, proc.ErrInvalidOutput) {
		t.Fatalf("probe: %v", err)
	}
	if _, err := ProbeVideo(dl(), tools, "-i"); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("dash path: %v", err)
	}
}

func TestArtwork(t *testing.T) {
	png := `printf '\211PNG\r\n\032\nxyz'`
	for _, c := range []struct {
		name, body string
		want       string
		wantErr    error
	}{
		{"a picture", png, "\x89PNG\r\n\x1a\nxyz", nil},
		{"no picture", `echo 'Output file does not contain any stream' >&2; exit 1`, "", nil},
		{"not a png", `printf 'JFIF'`, "", proc.ErrInvalidOutput},
		{"ffmpeg fails", `exit 3`, "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			tools, _ := fakeTools(t, c.body, `true`)
			got, err := Artwork(dl(), tools, "/m/a.mp3")
			if !errors.Is(err, c.wantErr) || string(got) != c.want {
				t.Fatalf("got %q, %v", got, err)
			}
			if c.want == "" && got != nil {
				t.Fatal("no artwork is nil")
			}
		})
	}
}

func TestArtworkReturnsDeadlineErrors(t *testing.T) {
	tools, _ := fakeTools(t, `true`, `true`)
	fake := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	d := wait.Cleanup.Start(fake)
	fake.Advance(24 * time.Hour)
	got, err := Artwork(d, tools, "/m/a.mp3")
	if !errors.Is(err, wait.ErrTimeout) || got != nil {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestNewRefusesWrongPrograms(t *testing.T) {
	progs, err := proc.NewPrograms(proc.Commands{Exiftool: "e", FFmpeg: "f", FFprobe: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(progs.FFprobe, progs.FFmpeg, Options{}); !errors.Is(err, ErrNotProgram) {
		t.Fatal(err)
	}
	if _, err := New(progs.FFmpeg, progs.Exiftool, Options{}); !errors.Is(err, ErrNotProgram) {
		t.Fatal(err)
	}
	if _, err := New(proc.Program{}, progs.FFprobe, Options{}); !errors.Is(err, ErrNotProgram) {
		t.Fatal(err)
	}
}

func TestOptionsDefaults(t *testing.T) {
	if got := (Options{}).threadsArg(); !reflect.DeepEqual(got, []string{"-threads", "1"}) {
		t.Fatal(got)
	}
	if got := (Options{Threads: -3}).threadsArg(); !reflect.DeepEqual(got, []string{"-threads", "1"}) {
		t.Fatal(got)
	}
}

func TestSemanticFrameArgs(t *testing.T) {
	o := Options{Threads: 3}
	got, err := o.SemanticFrameArgs("/m/v.mp4", "/t/o.jpg", 3_723_456)
	want := []string{"-ss", "01:02:03.456", "-i", "/m/v.mp4", "-frames:v", "1", "-q:v", "2", "-f", "image2", "-y", "-threads", "3", "/t/o.jpg"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v", got, err)
	}
	got, _ = Options{}.SemanticFrameArgs("i", "o", -5)
	if got[1] != "00:00:00.000" || got[len(got)-3] != "-threads" || got[len(got)-2] != "1" {
		t.Fatalf("negative / default threads: %q", got)
	}
	if _, err := o.SemanticFrameArgs("-i", "o", 0); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("dash path: %v", err)
	}
	if _, err := o.SemanticFrameArgs("i", "", 0); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("empty out: %v", err)
	}
}

func TestSceneArgs(t *testing.T) {
	got, err := SceneArgs("/m/web.mp4", 0.35)
	want := []string{"-i", "/m/web.mp4", "-vf", "select='gt(scene,0.35)',showinfo", "-vsync", "vfr", "-f", "null", "-"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := SceneArgs("-x", 0.3); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("dash: %v", err)
	}
	if _, err := SceneArgs("x", math.NaN()); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("nan: %v", err)
	}
}

func TestParseShowinfo(t *testing.T) {
	stderr := []byte(`
[Parsed_showinfo_1 @ 0x] n:0 pts:0 pts_time:1.234 pos:123
[Parsed_showinfo_1 @ 0x] n:1 pts:100 pts_time:12.5 pos:456
`)
	cases := []struct {
		name string
		in   []byte
		dur  float64
		want []int32
	}{
		{"old test lines", stderr, 0, []int32{1234, 12500}},
		{"duration bound drops later cuts", stderr, 10, []int32{1234}},
		{"bound is inclusive after rounding", stderr, 12.5, []int32{1234, 12500}},
		{"repeats and disorder", []byte("pts_time:5\npts_time:2\npts_time:5.0004\npts_time:2\n"), 0, []int32{2000, 5000}},
		{"junk lines", []byte("pts_time:\npts_time:abc\npts_time:-1\nno marker\npts_time: 3 pos:1\n"), 0, []int32{3000}},
		{"empty", nil, 5, nil},
	}
	for _, c := range cases {
		if got := ParseShowinfo(c.in, c.dur); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSemanticFrameAndSceneCutsRun(t *testing.T) {
	tools, dir := fakeTools(t, `echo '[Parsed_showinfo_1 @ 0x] n:0 pts_time:7.5' >&2; echo '[x] pts_time:2.25' >&2`, `true`)
	if err := SemanticFrame(dl(), tools, "/m/v.mp4", "/t/o.jpg", 1500); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "ffmpeg.args"))
	if !strings.HasPrefix(string(args), "-ss\n00:00:01.500\n-i\n/m/v.mp4\n") {
		t.Fatalf("args: %q", args)
	}
	cuts, err := SceneCuts(dl(), tools, "/m/web.mp4", 0.4, 60)
	if err != nil || !reflect.DeepEqual(cuts, []int32{2250, 7500}) {
		t.Fatalf("cuts %v, %v", cuts, err)
	}
	args, _ = os.ReadFile(filepath.Join(dir, "ffmpeg.args"))
	if !strings.Contains(string(args), "select='gt(scene,0.4)',showinfo") {
		t.Fatalf("args: %q", args)
	}
	if err := SemanticFrame(dl(), tools, "-bad", "/o", 0); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("dash: %v", err)
	}
}

func TestSceneCutsFailureAndDeadline(t *testing.T) {
	failing, _ := fakeTools(t, `echo '[x] pts_time:2' >&2; exit 1`, `true`)
	cuts, err := SceneCuts(dl(), failing, "/m/web.mp4", 0.4, 60)
	if cuts != nil || err != nil {
		t.Fatalf("a failed run answers no cuts: %v, %v", cuts, err)
	}
	if _, err := SceneCuts(dl(), failing, "-x", 0.4, 60); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("bad path: %v", err)
	}
	fake := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	d := wait.Cleanup.Start(fake)
	fake.Advance(24 * time.Hour)
	if cuts, err := SceneCuts(d, failing, "/m/web.mp4", 0.4, 60); !errors.Is(err, wait.ErrTimeout) || cuts != nil {
		t.Fatalf("deadline: %v, %v", cuts, err)
	}
}
