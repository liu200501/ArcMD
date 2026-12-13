package app

import "testing"

// Dragging images in with the image host enabled shows an upload progress toast
// that counts images done, then reports the outcome in place.
func TestImageUploadProgressToast(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()

	a.showUploadProgress(1, 3)
	tt.Frame()
	if !tt.HasText("正在上传图片到图床") {
		t.Fatal("progress toast title not shown")
	}
	if !tt.HasText("已完成 1 / 3") {
		t.Fatal("progress count not shown")
	}

	a.finishUploadProgress(3, 3)
	tt.Frame()
	if !tt.HasText("已上传 3 张图片到图床") {
		t.Fatal("upload outcome not shown")
	}
}
