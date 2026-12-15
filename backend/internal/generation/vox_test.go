package generation

import (
	"context"
	"testing"
)

type voxMock struct{}

func (voxMock) CloneVox(_ context.Context, id, text string, precise bool, speed string) ([]byte, error) {
	if id != "qAb" || text != "测试" || !precise || speed != "1" {
		panic("voice parameters changed")
	}
	return []byte("mock"), nil
}
func TestVoxDispatch(t *testing.T) {
	ctx := WithRuntime(context.Background(), Runtime{Vox: voxMock{}})
	in := Input{Mode: "audio", Prompt: "测试", Config: Config{BaseURL: "https://openbmb-voxcpm-demo.hf.space/gradio_api", InterfaceType: "openai-audio", Model: "voxcpm2-precise", AudioVoice: "qAb", AudioSpeed: "1"}}
	if e := validatePreparedInput(ctx, in); e != nil {
		t.Fatal(e)
	}
	if out, e := RunAudioTask(ctx, in); e != nil || out["audio"] == nil {
		t.Fatal(e)
	}
	in.Config.BaseURL = "https://example.invalid"
	if _, e := RunAudioTask(ctx, in); e == nil {
		t.Fatal("unexpected provider")
	}
}
