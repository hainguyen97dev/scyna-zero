package config

import (
	"os"
	"path/filepath"
	"testing"
)

type svcCfg struct {
	Service struct {
		Name string `json:"name"`
		Mode string `json:"mode"`
	} `json:"service"`
	NATS struct {
		URL        string `json:"url"`
		QueueGroup string `json:"queue_group"`
	} `json:"nats"`
	Rest struct {
		Timeout int `json:"timeout"`
	} `json:"rest"`
}

func TestPrecedenceDefaultsFileEnv(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "cfg.json")
	if err := os.WriteFile(file, []byte(`{"service":{"mode":"rest"},"nats":{"url":"nats://file"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCYNA_NATS_URL", "nats://env")
	t.Setenv("SCYNA_REST_TIMEOUT", "5")

	l := New()
	def := svcCfg{}
	def.Service.Name = "editing"
	def.Service.Mode = "worker"
	def.NATS.QueueGroup = "API"
	if err := l.Defaults(def); err != nil {
		t.Fatal(err)
	}
	if err := l.File(file); err != nil {
		t.Fatal(err)
	}
	l.Env("nats.url", "SCYNA_NATS_URL")
	l.Env("rest.timeout", "SCYNA_REST_TIMEOUT")

	var out svcCfg
	if err := l.Unmarshal(&out); err != nil {
		t.Fatal(err)
	}
	if out.Service.Name != "editing" {
		t.Errorf("default phải giữ: name=%q", out.Service.Name)
	}
	if out.Service.Mode != "rest" {
		t.Errorf("file ghi đè default: mode=%q", out.Service.Mode)
	}
	if out.NATS.URL != "nats://env" {
		t.Errorf("env thắng file: url=%q", out.NATS.URL)
	}
	if out.NATS.QueueGroup != "API" {
		t.Errorf("default giữ: queue_group=%q", out.NATS.QueueGroup)
	}
	if out.Rest.Timeout != 5 {
		t.Errorf("env suy kiểu int: timeout=%d", out.Rest.Timeout)
	}
}

func TestFileMissingIsIgnored(t *testing.T) {
	if err := New().File("/no/such/file.json"); err != nil {
		t.Fatalf("file thiếu nên bỏ qua, gặp %v", err)
	}
}
