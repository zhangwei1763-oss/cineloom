package mediatools

import "testing"

func TestAdaptiveSplitRanges(t *testing.T) {
	o := VideoSplitOptions{Mode: "scenes", AdaptiveDuration: true, SegmentSeconds: 30, MaxSegments: 12}
	for _, ms := range []int64{24000, 30000, 35000, 45000, 60000, 60001, 360000} {
		r := PlanVideoSplitRanges(ms, nil, o)
		if int64(len(r)) != (ms+29999)/30000 || r[len(r)-1].EndMs != ms {
			t.Fatal(ms, r)
		}
		for i, v := range r {
			if v.EndMs-v.StartMs > 30000 || v.EndMs <= v.StartMs || (i > 0 && r[i-1].EndMs != v.StartMs) {
				t.Fatal(r)
			}
		}
	}
	r := PlanVideoSplitRanges(35000, []int64{16000}, o)
	if r[1].StartMs != 16000 || r[1].StartKind != "scene_cut" {
		t.Fatal(r)
	}
	if ValidateSplitDurationCap(360001, o) == nil {
		t.Fatal("missing upper bound")
	}
	o.SegmentSeconds = 4
	r = PlanVideoSplitRanges(4100, nil, o)
	if len(r) != 2 || r[0].EndMs > 4000 || r[1].EndMs != 4100 {
		t.Fatal(r)
	}
}
