package files

import "testing"

func TestMosaic(t *testing.T) {
	got := mosaic([]byte(`{"stream_groups":[{"disposition":{"default":0},"components":[{"width":9}]},{"disposition":{"default":1},"components":[{"width":900,"height":500,"horizontal_offset":0,"vertical_offset":0,
		"subcomponents":[{"stream_index":3,"tile_horizontal_offset":0,"tile_vertical_offset":0},{"stream_index":4,"tile_horizontal_offset":512,"tile_vertical_offset":0}]}]}]}`))
	if got != "[0:3][0:4]xstack=inputs=2:layout=0_0|512_0,crop=900:500:0:0" {
		t.Error(got)
	}
	if got := mosaic([]byte(`{}`)); got != "" {
		t.Error(got)
	}
	if turn([]byte("x\x00\x00\x00\x09irot\x03")) != ",transpose=1" || turn([]byte("\x00\x00\x00\x09irot")) != "" {
		t.Error("turn")
	}
}
