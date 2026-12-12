package shares

import "testing"

func TestUsage(t *testing.T) {
	who := `{"sessions":{"7":{"username":"nas-2"}},"tcons":{"1":{"service":"Café ü","session_id":"7","machine":"10.0.0.5"},"2":{"service":"IPC$","session_id":"7","machine":"10.0.0.5"}}}`
	count := `{"SMB2 Calls":{"smb2_read":{"outbytes":9}},"Extended Profile":{"Café ü:177906.0[fe80::1]":{"SMB2 Calls":{"smb2_read":{"count":4,"inbytes":452,"outbytes":30},"smb2_write":{"inbytes":20,"outbytes":3}}}}}`
	u, err := parseUsage([]byte(who), []byte(count), map[string]string{"nas-2": "Zoë"})
	if err != nil || len(u.Conns) != 1 || u.Conns[0] != (Conn{"Café ü", "Zoë", "10.0.0.5"}) {
		t.Fatal(u, err)
	}
	if len(u.Traffic) != 1 || u.Traffic[0] != (Traffic{"Café ü:177906.0[fe80::1]", "Café ü", 20, 30}) {
		t.Fatal(u.Traffic)
	}
	if u, err := parseUsage([]byte(`{"sessions":{},"tcons":{}}`), []byte(`{}`), nil); err != nil || len(u.Conns)+len(u.Traffic) != 0 {
		t.Fatal(u, err)
	}
	if _, err := parseUsage([]byte("x"), []byte(`{}`), nil); err == nil {
		t.Fatal("bad output accepted")
	}
}
