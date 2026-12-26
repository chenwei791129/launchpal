package launchctl

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"howett.net/plist"
)

type dict = map[string]any

func writeTestPlist(t *testing.T, dir, label string, extra dict) string {
	t.Helper()
	pd := dict{"Label": label, "Program": "/usr/bin/true"}
	maps.Copy(pd, extra)
	data, err := encodeDict(pd)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, label+".plist")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseSocketActivation(t *testing.T) {
	inetd := dict{"Wait": false, "Instances": uint64(42)}
	listener := func(socket dict) dict { return dict{"Listeners": socket} }
	tcp := listener(dict{"SockServiceName": "2222"})
	unsupported := SocketActivation{Status: SocketUnsupported}
	for _, tc := range []struct {
		name           string
		sockets, inetd any
		want           SocketActivation
	}{
		{"absent", nil, nil, SocketActivation{Status: SocketDisabled}},
		{"port", tcp, inetd, SocketActivation{Status: SocketEnabled, Port: "2222"}},
		{"name and address", dict{"ssh": dict{"SockServiceName": "ssh", "SockNodeName": "::1"}}, inetd, SocketActivation{Status: SocketEnabled, Port: "ssh", Address: "::1"}},
		{"explicit TCP", listener(dict{"SockServiceName": "2222", "SockType": "stream"}), inetd, SocketActivation{Status: SocketEnabled, Port: "2222"}},
		{"UDP", listener(dict{"SockServiceName": "2222", "SockType": "dgram"}), inetd, unsupported},
		{"launch_activate_socket job", tcp, nil, unsupported},
		{"inetd without sockets", nil, inetd, unsupported},
		{"wait mode", tcp, dict{"Wait": true}, unsupported},
		{"two sockets", dict{"a": dict{"SockServiceName": "1"}, "b": dict{"SockServiceName": "2"}}, inetd, unsupported},
		{"socket array", dict{"a": []any{dict{"SockServiceName": "1"}}}, inetd, unsupported},
		{"unix socket", listener(dict{"SockPathName": "/tmp/s"}), inetd, unsupported},
		{"extra sub-key", listener(dict{"SockServiceName": "ssh", "Bonjour": true}), inetd, unsupported},
		{"integer port", listener(dict{"SockServiceName": uint64(2222)}), inetd, unsupported},
		{"empty address", listener(dict{"SockServiceName": "2222", "SockNodeName": ""}), inetd, SocketActivation{Status: SocketUnsupported}},
		{"unresolvable service name", listener(dict{"SockServiceName": "no-such-service-name"}), inetd, SocketActivation{Status: SocketUnsupported}},
		{"missing port", listener(dict{"SockNodeName": "::1"}), inetd, unsupported},
		{"wrong types", "x", 1, unsupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseSocketActivation(tc.sockets, tc.inetd); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestValidateSocketActivation(t *testing.T) {
	for _, tc := range []struct {
		port, address string
		ok            bool
	}{
		{"1", "", true},
		{"65535", "127.0.0.1", true},
		{"ssh", "localhost", true},
		{"2222", "fe80::1%lo0", true},
		{"", "", false},
		{"0", "", false},
		{"65536", "", false},
		{"-1", "", false},
		{"22 22", "", false},
		{"no-such-service-name", "", false},
		{"2222", "127.0.0.1:2222", false},
		{"2222", "127.0.0.999", false},
		{"2222", "local host", false},
	} {
		err := validateSocketActivation(SocketActivation{Status: SocketEnabled, Port: tc.port, Address: tc.address})
		if (err == nil) != tc.ok {
			t.Errorf("port %q address %q: err = %v, want ok = %v", tc.port, tc.address, err, tc.ok)
		}
	}
	if err := validateSocketActivation(SocketActivation{}); err != nil {
		t.Errorf("zero value must mean off, got %v", err)
	}
}

func TestSocketActivationUpdate(t *testing.T) {
	const label = "com.example.socket"
	supported := dict{
		"Sockets":            dict{"Custom": dict{"SockServiceName": "2222", "SockNodeName": "127.0.0.1", "SockType": "stream"}},
		"inetdCompatibility": dict{"Wait": false, "Instances": uint64(42)},
	}
	unsupported := dict{"Sockets": dict{"Listeners": dict{"SockServiceName": "ssh", "Bonjour": []any{"ssh"}}}}
	for _, tc := range []struct {
		name           string
		existing       dict
		config         SocketActivation
		sockets, inetd any
	}{
		{"enable", nil, SocketActivation{Status: SocketEnabled, Port: "2222"},
			dict{"Listeners": dict{"SockServiceName": "2222"}}, dict{"Wait": false}},
		{"edit keeps hidden details", supported, SocketActivation{Status: SocketEnabled, Port: "2223"},
			dict{"Custom": dict{"SockServiceName": "2223", "SockType": "stream"}}, dict{"Wait": false, "Instances": uint64(42)}},
		{"disable", supported, SocketActivation{Status: SocketDisabled}, nil, nil},
		{"unsupported is untouched", unsupported, SocketActivation{Status: SocketUnsupported}, unsupported["Sockets"], nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir()) // Never call the real launchctl.
			dir := t.TempDir()
			path := writeTestPlist(t, dir, label, tc.existing)
			helper := &fakeAdminClient{}
			system := &SystemManager{readOnlyManager: readOnlyManager{basePath: dir, serviceType: ServiceTypeSystem}}
			system.SetAdminClient(helper)
			config := &ServiceConfig{Label: label, Program: "/usr/bin/false", SocketActivation: tc.config}
			if err := system.Update(label, config); err != nil {
				t.Fatal(err)
			}
			if err := (&UserManager{launchAgentsPath: dir}).Update(label, config); err != nil {
				t.Fatal(err)
			}
			written, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, data := range [][]byte{written, helper.lastWriteData} {
				var got dict
				if _, err := plist.Unmarshal(data, &got); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got["Sockets"], tc.sockets) || !reflect.DeepEqual(got["inetdCompatibility"], tc.inetd) {
					t.Errorf("Sockets = %v, inetdCompatibility = %v; want %v, %v", got["Sockets"], got["inetdCompatibility"], tc.sockets, tc.inetd)
				}
			}
		})
	}
}

func TestSocketActivationClone(t *testing.T) {
	dir := t.TempDir()
	writeTestPlist(t, dir, "com.example.source", dict{
		"Sockets":            dict{"Custom": dict{"SockServiceName": "2222", "SockType": "stream"}},
		"inetdCompatibility": dict{"Wait": false, "Instances": 42},
	})
	m := &UserManager{launchAgentsPath: dir}
	config := &ServiceConfig{Label: "com.example.copy", Program: "/usr/bin/true",
		SocketActivation: SocketActivation{Status: SocketEnabled, Port: "2223", CloneFrom: "com.example.source"}}
	if err := m.Create(config); err != nil {
		t.Fatal(err)
	}
	got, err := readPlistMap(filepath.Join(dir, "com.example.copy.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if want := (dict{"Custom": dict{"SockServiceName": "2223", "SockType": "stream"}}); !reflect.DeepEqual(got["Sockets"], want) {
		t.Errorf("Sockets = %v, want %v", got["Sockets"], want)
	}
	if want := (dict{"Wait": false, "Instances": uint64(42)}); !reflect.DeepEqual(got["inetdCompatibility"], want) {
		t.Errorf("inetdCompatibility = %v, want %v", got["inetdCompatibility"], want)
	}

	// These must fail rather than reuse the port or drop settings silently.
	writeTestPlist(t, dir, "com.example.ssh", dict{
		"Sockets":            dict{"Listeners": dict{"SockServiceName": "ssh"}},
		"inetdCompatibility": dict{"Wait": false},
	})
	writeTestPlist(t, dir, "com.example.plain", nil)
	config.Label = "com.example.other"
	for _, tc := range []struct{ source, port string }{
		{"com.example.ssh", "22"},
		{"com.example.source", "02222"},
		{"com.example.plain", "2223"},
		{"com.example.missing", "2223"},
	} {
		config.SocketActivation.CloneFrom, config.SocketActivation.Port = tc.source, tc.port
		if err := m.Create(config); err == nil {
			t.Errorf("Create from %s on port %s succeeded", tc.source, tc.port)
		}
	}
}

func TestSystemSocketActivation(t *testing.T) {
	const label = "com.example.socket"
	dir := t.TempDir()
	writeTestPlist(t, dir, label, dict{
		"Sockets":            dict{"Listeners": dict{"SockServiceName": "2222"}},
		"inetdCompatibility": dict{"Wait": false},
	})
	// `launchctl print` succeeds only when the job is loaded.
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	m := readOnlyManager{basePath: dir, serviceType: ServiceTypeSystem}
	for exit, want := range map[string]string{"0": StatusLoaded, "113": StatusStopped} {
		shim := []byte("#!/bin/sh\nexit " + exit + "\n")
		if err := os.WriteFile(filepath.Join(bin, "launchctl"), shim, 0755); err != nil {
			t.Fatal(err)
		}
		svc, err := m.getWithStatus(label, nil, ProcessTable{}, map[string]int{"root": 0})
		if err != nil {
			t.Fatal(err)
		}
		if svc.Status != want {
			t.Errorf("launchctl exit %s: status = %q, want %q", exit, svc.Status, want)
		}
	}

	helper := &fakeAdminClient{}
	system := &SystemManager{readOnlyManager: m}
	system.SetAdminClient(helper)
	if err := system.Start(label); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Bootstrap:" + filepath.Join(dir, label+".plist")}; !slices.Equal(helper.calls(), want) {
		t.Errorf("calls = %v, want %v (no Kickstart without a connection)", helper.calls(), want)
	}
}
