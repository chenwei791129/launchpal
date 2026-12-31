package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"launchpal/internal/launchctl"
	"launchpal/internal/rotation"
)

func rotationApp(t *testing.T) (*App, string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	return NewApp(), home
}

func TestCreateRotationPartialSuccess(t *testing.T) {
	app, home := rotationApp(t)
	// A symlink is deliberately ineligible. No job should be registered.
	p := filepath.Join(home, "log")
	if err := os.Symlink(filepath.Join(home, "target"), p); err != nil {
		t.Fatal(err)
	}
	cfg := launchctl.ServiceConfig{Label: "example", Program: "/bin/true", StderrPath: p}
	warning, err := app.CreateService(cfg)
	if err != nil || !strings.Contains(warning, "saved") {
		t.Fatalf("warning=%q err=%v", warning, err)
	}
	if s := app.GetUserRotationStatus(cfg.Label, "stderr"); s.Enabled || s.State != "Failed" {
		t.Fatal(s)
	}
	content, err := app.GetPlist(cfg.Label)
	if err != nil || !strings.Contains(content, "StandardErrorPath") || strings.Contains(content, "rotateLogs") {
		t.Fatal("service was rolled back or contains a non-launchd key")
	}
	if _, err = app.CreateService(cfg); err == nil {
		t.Fatal("duplicate service was accepted")
	}
	if _, err = os.Stat(filepath.Join(home, "Library", "LaunchAgents", rotation.AgentLabel+".plist")); !os.IsNotExist(err) {
		t.Fatal("unexpected job")
	}
}

func TestNoLogPathAndReservedAgent(t *testing.T) {
	app, _ := rotationApp(t)
	cfg := launchctl.ServiceConfig{Label: "example", Program: "/bin/true"}
	if warning, err := app.CreateService(cfg); err != nil || warning != "" {
		t.Fatal(warning, err)
	}
	if s := app.GetUserRotationStatus(cfg.Label, "stdout"); s.Enabled || s.State != "Disabled" {
		t.Fatal(s)
	}
	cfg.Label = rotation.AgentLabel
	if _, err := app.CreateService(cfg); err == nil {
		t.Fatal("job label not reserved")
	}
}

func TestStartupBindsAdminBeforeRotationSync(t *testing.T) {
	app, _ := rotationApp(t)
	ctx := context.Background()
	called := false
	app.startupWithSync(ctx, func() error {
		called = true
		event, ok := app.admin.event.(*wailsEventEmitter)
		if !ok || event.ctx != ctx || app.ctx != ctx {
			t.Fatal("admin events not bound before rotation sync")
		}
		return os.ErrPermission
	})
	if !called {
		t.Fatal("rotation sync skipped")
	}
}
