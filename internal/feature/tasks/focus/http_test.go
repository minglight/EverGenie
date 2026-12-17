package focus

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/sdk"
)

func post(t *testing.T, h http.Handler, path string, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw)))
	return rec.Code, rec.Body.Bytes()
}

// 從 HTTP 打進真的模組：沒帶 by 擋、一輪來回、錯誤碼對到 HTTP 狀態。
func TestFocusHTTPRoundTrip(t *testing.T) {
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2), important("SEC-3", 3), important("SEC-4", 4)}}
	m, _ := newModule(t, "", src)
	mux, err := app.New(m).Mux()
	if err != nil {
		t.Fatal(err)
	}
	if code, body := post(t, mux, "/api/focus/add", map[string]any{"id": "SEC-4"}); code != http.StatusBadRequest || !strings.Contains(string(body), "操作者") {
		t.Fatalf("沒帶 by：%d %s", code, body)
	}
	code, body := post(t, mux, "/api/focus/list", map[string]any{})
	var list sdk.FocusListResponse
	if code != http.StatusOK || json.Unmarshal(body, &list) != nil || ids(list.Items) != "SEC-1,SEC-2,SEC-3" || !strings.Contains(string(body), `"done":false`) {
		t.Fatalf("list：%d %s", code, body)
	}
	if code, body = post(t, mux, "/api/focus/add", map[string]any{"id": "SEC-4", "by": map[string]string{"name": "owner(web)"}}); code != http.StatusConflict || !strings.Contains(string(body), "今天三件已經滿了，先換掉一件") {
		t.Fatalf("滿了：%d %s", code, body)
	}
	code, body = post(t, mux, "/api/focus/remove", map[string]any{"kind": "task", "id": "SEC-1", "by": map[string]string{"name": "owner(web)"}})
	var removed sdk.FocusRemoveResponse
	if code != http.StatusOK || json.Unmarshal(body, &removed) != nil || removed.Added == nil || removed.Added.ID != "SEC-4" {
		t.Fatalf("換一件：%d %s", code, body)
	}
	if code, body = post(t, mux, "/api/focus/more", map[string]any{"by": map[string]string{"name": "owner(web)"}}); code != http.StatusConflict {
		t.Fatalf("還沒做完不能再挑：%d %s", code, body)
	}
}
