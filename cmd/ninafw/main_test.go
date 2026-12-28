package main

import "testing"

func TestFindAsset(t *testing.T) {
	arduino3 := []string{"NINA-arduino.mbed_nano.nanorp2040connect.bin", "NINA-arduino.megaavr.uno2018.bin", "NINA.bin"}
	arduino148 := []string{"NINA_W102-v1.4.8-Nano-RP2040-Connect.bin", "NINA_W102-v1.4.8-UNO-WIFI-REV2.bin", "NINA_W102-v1.4.8.bin"}
	adafruit34 := []string{"NINA_ADAFRUIT-esp32-3.4.0_Debug.bin", "NINA_ADAFRUIT-fruitjam_c6-3.4.0.bin", "NINA_ADAFRUIT-esp32-3.4.0.bin"}
	for _, tc := range []struct {
		target, version string
		assets          []string
		want            string
	}{
		{"nano-rp2040", "3.0.2", arduino3, "NINA-arduino.mbed_nano.nanorp2040connect.bin"},
		{"arduino-nano33", "3.0.2", arduino3, "NINA.bin"},
		{"nano-rp2040", "1.4.8", arduino148, "NINA_W102-v1.4.8-Nano-RP2040-Connect.bin"},
		{"arduino-mkrwifi1010", "1.4.8", arduino148, "NINA_W102-v1.4.8.bin"},
		{"nano-rp2040", "1.4.4", []string{"NINA_W102-v1.4.4.bin"}, ""},
		{"pyportal", "3.4.0", adafruit34, "NINA_ADAFRUIT-esp32-3.4.0.bin"},
		{"pyportal", "1.7.7", []string{"NINA_W102-1.7.7.bin"}, "NINA_W102-1.7.7.bin"},
	} {
		r := release{Version: tc.version}
		for _, name := range tc.assets {
			r.Assets = append(r.Assets, asset{Name: name})
		}
		got, err := r.find(targets[tc.target])
		if got.Name != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%s %s: got %q, %v, want %q", tc.target, tc.version, got.Name, err, tc.want)
		}
	}
}

func TestVerify(t *testing.T) {
	const digest = "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	for _, tc := range []struct {
		data, digest string
		ok           bool
	}{
		{"abc", digest, true},
		{"abc", "", true},
		{"abd", digest, false},
		{"abcd", "", false},
		{"abc", "md5:900150983cd24fb0d6963f7d28e17f72", false},
	} {
		if err := (asset{Size: 3, Digest: tc.digest}).verify([]byte(tc.data)); (err == nil) != tc.ok {
			t.Errorf("%q %q: %v", tc.data, tc.digest, err)
		}
	}
}

func TestCheckImage(t *testing.T) {
	image := make([]byte, 0x1001)
	if checkImage(image) == nil || checkImage(nil) == nil {
		t.Error("accepted an invalid image")
	}
	image[0x1000] = 0xE9
	if err := checkImage(image); err != nil {
		t.Error(err)
	}
}

func TestFindPort(t *testing.T) {
	const ports = "Port                 ID        Boards\n" +
		"/dev/ttyACM0         2341:005E nano-rp2040\n" +
		"/dev/ttyACM1         239A:8035 pyportal, other\n"
	for _, tc := range []struct{ target, port, want string }{
		{"nano-rp2040", "", "/dev/ttyACM0"},
		{"pyportal", "", "/dev/ttyACM1"},
		{"pybadge", "", ""},
		{"pybadge", "/dev/ttyACM1", "/dev/ttyACM1"},
		{"nano-rp2040", "/dev/ttyACM2", ""},
	} {
		if got := findPort(ports, tc.target, tc.port); got != tc.want {
			t.Errorf("%s %q: got %q, want %q", tc.target, tc.port, got, tc.want)
		}
	}
}
