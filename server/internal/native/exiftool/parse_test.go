package exiftool

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

func offs(m int16) *int16 { return &m }

func TestParseDateTimeWithCaptureOffsetTable(t *testing.T) {
	cases := []struct {
		name, date, offset string
		want               time.Time
		wantOff            *int16
		wantErr            bool
	}{
		{"local plus offset field", "2024:04:11 16:00:26", "-04:00", time.Date(2024, 4, 11, 20, 0, 26, 0, time.UTC), offs(-240), false},
		{"embedded offset", "2024-04-11T16:00:26-04:00", "", time.Date(2024, 4, 11, 20, 0, 26, 0, time.UTC), offs(-240), false},
		{"fraction kept", "2025:09:28 03:42:29.97-05:00", "", time.Date(2025, 9, 28, 8, 42, 29, 970_000_000, time.UTC), offs(-300), false},
		{"no offset anywhere", "2024:04:11 16:00:26", "", time.Date(2024, 4, 11, 16, 0, 26, 0, time.UTC), nil, false},
		{"Z suffix", "2024-04-11T16:00:26Z", "", time.Date(2024, 4, 11, 16, 0, 26, 0, time.UTC), offs(0), false},
		{"offset without colon", "2024:04:11 16:00:26", "+0530", time.Date(2024, 4, 11, 10, 30, 26, 0, time.UTC), offs(330), false},
		{"bad offset falls back", "2024:04:11 16:00:26", "bogus", time.Date(2024, 4, 11, 16, 0, 26, 0, time.UTC), nil, false},
		{"offset out of range falls back", "2024:04:11 16:00:26", "+15:00", time.Date(2024, 4, 11, 16, 0, 26, 0, time.UTC), nil, false},
		{"garbage date", "yesterday", "+01:00", time.Time{}, nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, off, err := parseDateTimeWithCaptureOffset(c.date, c.offset)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v", err)
			}
			if c.wantErr {
				return
			}
			if !got.Equal(c.want) || got.Location() != time.UTC {
				t.Fatalf("time = %v, want %v", got, c.want)
			}
			if !reflect.DeepEqual(off, c.wantOff) {
				t.Fatalf("offset = %v, want %v", deref(off), deref(c.wantOff))
			}
		})
	}
}

func deref(p *int16) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestParseGPSCoordinateTable(t *testing.T) {
	cases := []struct {
		in      string
		want    float64
		wantErr bool
	}{
		{"0", 0, false},
		{"-33.5", -33.5, false},
		{"30 deg 13' 57.47\" N", 30 + 13.0/60 + 57.47/3600, false},
		{"30 deg 13' 57.47\" S", -(30 + 13.0/60 + 57.47/3600), false},
		{"10 deg 30' 0\" W", -10.5, false},
		{"12.5 N", 12.5, false},
		{"12.5 W", -12.5, false},
		{"30 deg 13' 57\"", 0, true},
		{"", 0, true},
		{"north", 0, true},
	}
	for _, c := range cases {
		got, err := parseGPSCoordinate(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("%q: err = %v", c.in, err)
			continue
		}
		if !c.wantErr && (got-c.want > 1e-9 || c.want-got > 1e-9) {
			t.Errorf("%q = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestParseUnitsTable(t *testing.T) {
	br := map[string]int{"128 kbps": 128000, "1.5 Mbps": 1000000, "320000": 320000, "64 kb/s": 64000, "9 bps": 9}
	for in, want := range br {
		if got, err := parseBitrate(in); err != nil || got != want {
			t.Errorf("parseBitrate(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := parseBitrate("fast"); err == nil {
		t.Error("bitrate fast")
	}
	sr := map[string]int{"44100": 44100, "44.1 kHz": 44000, "48000 Hz": 48000}
	for in, want := range sr {
		if got, err := parseSampleRate(in); err != nil || got != want {
			t.Errorf("parseSampleRate(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	fr := map[string]float64{"30": 30, "30000/1001": 30000.0 / 1001, "29.97 fps": 29.97}
	for in, want := range fr {
		if got, err := parseFrameRate(in); err != nil || got-want > 1e-9 || want-got > 1e-9 {
			t.Errorf("parseFrameRate(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := parseFrameRate("x/0"); err == nil {
		t.Error("frame rate x/0")
	}
}

func TestParseYearBoundIsTheCallersInstant(t *testing.T) {
	cases := []struct {
		in      string
		now     time.Time
		want    int
		wantErr bool
	}{
		{"2020", now, 2020, false},
		{"2036", now, 2036, false}, // now + 10
		{"2037", now, 0, true},
		{"2037", time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), 2037, false},
		{"1799", now, 0, true},
		{"2019-05-01", now, 2019, false},
		{"recorded in 1999 somewhere", now, 1999, false},
		{"", now, 0, true},
	}
	for _, c := range cases {
		got, err := parseYear(c.in, c.now)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("parseYear(%q, %v) = %d, %v", c.in, c.now.Year(), got, err)
		}
	}
}

func TestOrientationSwapsDimensions(t *testing.T) {
	cases := []struct {
		o        string
		swap     bool
		describe string
	}{
		{"", false, "none"}, {"1", false, ""}, {"2", false, ""}, {"3", false, ""}, {"4", false, ""},
		{"5", true, ""}, {"6", true, ""}, {"7", true, ""}, {"8", true, ""},
		{"Horizontal (normal)", false, ""}, {"Rotate 180", false, ""}, {"Mirror vertical", false, ""},
		{"Rotate 90 CW", true, ""}, {"Rotate 270 CW", true, ""},
		{"Mirror horizontal and rotate 270 CW", true, ""}, {"Mirror horizontal and rotate 90 CW", true, ""},
		{"something unknown", false, ""},
	}
	for _, c := range cases {
		w, h := correctDimensionsByOrientation(40, 30, c.o)
		want := [2]int{40, 30}
		if c.swap {
			want = [2]int{30, 40}
		}
		if [2]int{w, h} != want {
			t.Errorf("orientation %q gave %dx%d", c.o, w, h)
		}
	}
}

func TestRatingOnlyWholeStars(t *testing.T) {
	for _, r := range []string{"-1", "0", "3.5", "6", "invalid", ""} {
		if c := parseCommonMetadata(map[string]string{"Rating": r}, nil, KindPhoto); c.Rating != nil {
			t.Errorf("rating %q accepted", r)
		}
	}
	for _, r := range []string{"1", "5", " 3 ", "4.0"} {
		if c := parseCommonMetadata(map[string]string{"Rating": r}, nil, KindPhoto); c.Rating == nil {
			t.Errorf("rating %q refused", r)
		}
	}
}

func TestZeroGPSKept(t *testing.T) {
	c := parseCommonMetadata(map[string]string{"GPSLatitude": "0", "GPSLongitude": "0"}, nil, KindPhoto)
	if c.GPSLatitude == nil || c.GPSLongitude == nil || *c.GPSLatitude != 0 || *c.GPSLongitude != 0 {
		t.Fatal("zero coordinates dropped")
	}
	c = parseCommonMetadata(map[string]string{"GPSLatitude": "5"}, nil, KindPhoto)
	if c.GPSLatitude == nil || c.GPSLongitude != nil {
		t.Fatal("one coordinate")
	}
}

func TestParsePhoto(t *testing.T) {
	out := `[{
	  "Make":"NIKON CORPORATION","Model":"D850","LensModel":"24-70mm","ExposureTime":"1/250","FNumber":2.8,
	  "ISO":400,"FocalLength":"50.0 mm","Description":"XMP description","Caption-Abstract":"IPTC caption",
	  "ImageDescription":"EXIF description","ExposureCompensation":"+2/3",
	  "DateTimeOriginal":"2024:04:11 16:00:26","OffsetTimeOriginal":"-04:00",
	  "ImageWidth":"4032 pixels","ImageHeight":3024,"Orientation":"Rotate 90 CW","Rating":4,
	  "Keywords":["Travel","Night sky"],"Subject":["travel","Stars"],"HierarchicalSubject":"Places|Iceland",
	  "ContentIdentifier":"ABC\u0000\u0000","Ignored":null}]`
	r, err := Parse([]byte(out), KindPhoto, Options{}, now)
	if err != nil {
		t.Fatal(err)
	}
	p := r.Photo
	if r.Video != nil || r.Audio != nil || p == nil || r.Raw != nil {
		t.Fatalf("shape: %+v", r)
	}
	if p.CameraMake != "NIKON CORPORATION" || p.CameraModel != "D850" || p.LensModel != "24-70mm" ||
		p.ExposureTime != "1/250" || p.FNumber != 2.8 || p.IsoSpeed != 400 || p.FocalLength != 50 ||
		p.Description != "XMP description" || p.ContentIdentifier != "ABC" {
		t.Fatalf("photo: %+v", p)
	}
	if p.ExposureCompensation == nil || *p.ExposureCompensation < 0.666 || *p.ExposureCompensation > 0.667 {
		t.Fatalf("ev: %v", p.ExposureCompensation)
	}
	c := r.Common
	if c.TakenTime == nil || !c.TakenTime.Equal(time.Date(2024, 4, 11, 20, 0, 26, 0, time.UTC)) || *c.CaptureOffsetMinutes != -240 {
		t.Fatalf("time: %v %v", c.TakenTime, deref(c.CaptureOffsetMinutes))
	}
	if *c.Width != 3024 || *c.Height != 4032 || *c.Rating != 4 {
		t.Fatalf("dims/rating: %v %v %v", *c.Width, *c.Height, *c.Rating)
	}
	if want := []string{"Travel", "Night sky", "Stars", "Places|Iceland"}; !reflect.DeepEqual(c.Keywords, want) {
		t.Fatalf("keywords: %v", c.Keywords)
	}
}

// The old bitrate parser truncates before scaling: 2.5 Mbps is 2000000.
func TestParseVideo(t *testing.T) {
	out := `[{"VideoCodec":"avc1","Bitrate":"2.5 Mbps","VideoFrameRate":"30000/1001","Make":"Apple","Model":"iPhone",
	"Comment":"c","Title":"t","CreationDate":"2024:04:11 16:00:26-04:00","ContentIdentifier":"LIVE-1"}]`
	r, err := Parse([]byte(out), KindVideo, Options{}, now)
	if err != nil {
		t.Fatal(err)
	}
	v := r.Video
	if v.Codec != "avc1" || v.Bitrate != 2000000 || v.CameraMake != "Apple" || v.CameraModel != "iPhone" ||
		v.Description != "c" || v.ContentIdentifier != "LIVE-1" || v.FrameRate < 29.96 || v.FrameRate > 29.98 {
		t.Fatalf("video: %+v", v)
	}
	if r.Common.TakenTime == nil || !r.Common.TakenTime.Equal(time.Date(2024, 4, 11, 20, 0, 26, 0, time.UTC)) || *r.Common.CaptureOffsetMinutes != -240 {
		t.Fatalf("time: %v", r.Common.TakenTime)
	}
	if r.Common.Width != nil {
		t.Fatal("videos have no oriented photo dimensions here")
	}
}

func TestParseAudioWithoutRawHasSingleFieldCreditsOnly(t *testing.T) {
	out := `[{"Artist":["A & B","Guest"],"AlbumArtist":["Release Artist"],"MusicBrainzArtistID":["x","y"],"Title":"T"}]`
	r, err := Parse([]byte(out), KindAudio, Options{}, now)
	if err != nil {
		t.Fatal(err)
	}
	a := r.Audio
	if !reflect.DeepEqual(a.Artists, []string{"[A & B Guest]"}) || !reflect.DeepEqual(a.AlbumArtists, []string{"[Release Artist]"}) {
		t.Fatalf("credits: %v %v", a.Artists, a.AlbumArtists)
	}
	if a.ArtistIDs != nil || a.AlbumArtistIDs != nil {
		t.Fatalf("ids: %v %v", a.ArtistIDs, a.AlbumArtistIDs)
	}
}

func TestParseAudioKeepsAlbumArtistSeparateAndCreditsOrdered(t *testing.T) {
	out := `[{"Artist":["A & B","Guest"],"AlbumArtist":["Release Artist"],"Title":"Track","DiscNumber":"/",
	"TrackNumber":"3/12","TrackTotal":"12","Album":"Al","Genre":"Pop","Date":"2019-05-01","Compilation":"Yes",
	"AudioBitrate":"192 kbps","SampleRate":44100,"Channels":2,"FileTypeExtension":"mp3","MusicBrainzReleaseID":"rel"}]`
	r, err := Parse([]byte(out), KindAudio, Options{IncludeRaw: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	a := r.Audio
	// "%v" of a JSON array is "[A & B Guest]": the first-field text is the
	// old server's, the ordered list is the evidence.
	if a.Artist != "[A & B Guest]" || a.AlbumArtist != "[Release Artist]" {
		t.Fatalf("artist text: %q %q", a.Artist, a.AlbumArtist)
	}
	if !reflect.DeepEqual(a.Artists, []string{"A & B", "Guest"}) || !reflect.DeepEqual(a.AlbumArtists, []string{"Release Artist"}) {
		t.Fatalf("credits: %v %v", a.Artists, a.AlbumArtists)
	}
	if a.DiscNumber != nil {
		t.Fatal("disc number from /")
	}
	if a.TrackNumber == nil || *a.TrackNumber != 3 || a.TrackTotal == nil || *a.TrackTotal != 12 {
		t.Fatal("track numbers")
	}
	if a.Compilation == nil || !*a.Compilation || a.Year != 2019 || a.ReleaseDate != "2019-05-01" || a.ReleasePrecision != "day" ||
		a.Bitrate != 192000 || a.SampleRate != 44100 || a.Channels != 2 || a.Codec != "mp3" || a.ReleaseID != "rel" {
		t.Fatalf("audio: %+v", a)
	}
}

func TestParseRawKeptOnlyWhenAsked(t *testing.T) {
	out := []byte(`[{"B":1,"A":"x","Make":"M"}]`)
	r, err := Parse(out, KindPhoto, Options{IncludeRaw: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	if string(r.Raw) != `{"A":"x","B":1,"Make":"M"}` {
		t.Fatalf("raw: %s", r.Raw)
	}
	if r, _ = Parse(out, KindPhoto, Options{}, now); r.Raw != nil {
		t.Fatal("raw kept")
	}
}

func TestParseOutputShapes(t *testing.T) {
	for _, c := range []struct {
		name, out string
		wantErr   bool
	}{
		{"empty output", "", false},
		{"empty array", "[]", false},
		{"not json", "this is not json", true},
		{"object not array", `{"Make":"x"}`, true},
		{"truncated", `[{"Make":`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, err := Parse([]byte(c.out), KindPhoto, Options{}, now)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v", err)
			}
			if err == nil && (r.Photo == nil || *r.Photo != (Photo{})) {
				t.Fatalf("a read without tags is an empty photo: %+v", r.Photo)
			}
		})
	}
	if _, err := Parse([]byte("[]"), "SOUND", Options{}, now); err == nil {
		t.Fatal("bad kind")
	}
}

// Property: the keywords are distinct case-insensitively and in first-seen
// order, whatever the three tags hold.
func TestKeywordsDistinctProperty(t *testing.T) {
	pool := []string{"a", "A", "b", " b ", "", "c", "C", "d"}
	for mask := 0; mask < 1<<12; mask++ {
		pick := func(shift int) []string {
			var s []string
			for i := 0; i < 4; i++ {
				s = append(s, pool[(mask>>(shift+i*2))%len(pool)])
			}
			return s
		}
		raw, _ := json.Marshal(map[string]any{"Keywords": pick(0), "Subject": pick(1), "HierarchicalSubject": pick(2)})
		seen := map[string]bool{}
		for _, k := range parseEmbeddedKeywords(raw) {
			if k == "" || seen[lower(k)] {
				t.Fatalf("mask %d: duplicate or empty keyword %q", mask, k)
			}
			seen[lower(k)] = true
		}
	}
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func TestCriticalErrorTable(t *testing.T) {
	cases := map[string]bool{
		"":                         false,
		"Warning: Bad IFD":         false,
		"Error: File is empty":     true,
		"Error: Unknown file type": false,
		"Error: boom":              true,
		"Minor errors detected":    false,
	}
	for in, want := range cases {
		if got := criticalError(in); got != want {
			t.Errorf("criticalError(%q) = %v", in, got)
		}
	}
}
