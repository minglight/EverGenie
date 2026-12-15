package platform

import (
	"testing"
	"time"
)

// DEV-175（system GBK-8）：附件名字的兩種前綴（看板上傳、evergenie share）用同一個地方產生與解析，去掉前綴回原檔名；
// 不是這兩種寫法的名字原樣回。
func TestShareOriginalNameStripsBothPrefixes(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 1, 2, 0, time.UTC)
	cases := map[string]string{
		UploadShareName(now, [2]byte{0xab, 0x01}, "prod.env"): "prod.env",
		UploadShareName(now, [2]byte{}, ".env"):               ".env",
		IDShareName("id_rsa"):                                 "id_rsa",
		IDShareName(".git-credentials"):                       ".git-credentials",
		"photo.png":                                           "photo.png",
		"20261215-100102-abcd-":                               "20261215-100102-abcd-",
		"20261215-100102-ABCD-x.pem":                          "20261215-100102-ABCD-x.pem", // 上傳的十六進位是小寫
		"1700000000-aaaa-plan.pdf":                            "1700000000-aaaa-plan.pdf",
	}
	for in, want := range cases {
		if got := ShareOriginalName(in); got != want {
			t.Fatalf("%q → %q，要 %q", in, got, want)
		}
	}
	if n := UploadShareName(now, [2]byte{0xab, 0x01}, "a.png"); n != "20261215-100102-ab01-a.png" {
		t.Fatalf("看板上傳的寫法：%q", n)
	}
}
