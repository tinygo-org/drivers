package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type firmware struct {
	owner string
	// version is the release to use by default.
	version string
	// names are the file names used by the releases, newest first.
	// {version} is replaced with the release version.
	names []string
}

// Arduino nina-fw 3 removed the HCI UART mode that tinygo.org/x/bluetooth needs.
// https://github.com/tinygo-org/bluetooth/issues/440
const arduinoVersion = "2.0.0"

var (
	arduino = firmware{"arduino", arduinoVersion, []string{
		"NINA.bin",
		"NINA_W102-v{version}.bin",
	}}
	arduinoRP2040 = firmware{"arduino", arduinoVersion, []string{
		"NINA-arduino.mbed_nano.nanorp2040connect.bin",
		"NINA_W102-v{version}-Nano-RP2040-Connect.bin",
	}}
	adafruit = firmware{"adafruit", "latest", []string{
		"NINA_ADAFRUIT-esp32-{version}.bin",
		"NINA_W102-{version}.bin",
	}}
)

var targets = map[string]firmware{
	"arduino-mkrwifi1010": arduino,
	"arduino-nano33":      arduino,
	"nano-rp2040":         arduinoRP2040,
	"matrixportal-m4":     adafruit,
	"metro-m4-airlift":    adafruit,
	"pybadge":             adafruit,
	"pyportal":            adafruit,
}

func targetNames() []string {
	var names []string
	for name := range targets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type release struct {
	Version string  `json:"tag_name"`
	Assets  []asset `json:"assets"`
}

type asset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
	URL    string `json:"browser_download_url"`
}

func (r release) find(fw firmware) (asset, error) {
	for _, name := range fw.names {
		name = strings.ReplaceAll(name, "{version}", r.Version)
		for _, a := range r.Assets {
			if a.Name == name {
				return a, nil
			}
		}
	}
	return asset{}, fmt.Errorf("%s nina-fw %s has no firmware for this board", fw.owner, r.Version)
}

// fetch downloads the firmware into dir and returns the path of the file.
func fetch(fw firmware, version, dir string) (string, error) {
	path := "latest"
	if version != "latest" {
		path = "tags/" + url.PathEscape(version)
	}
	body, err := get("https://api.github.com/repos/" + fw.owner + "/nina-fw/releases/" + path)
	if err != nil {
		return "", err
	}
	var r release
	if err := json.Unmarshal(body, &r); err != nil {
		return "", err
	}
	a, err := r.find(fw)
	if err != nil {
		return "", err
	}

	fmt.Println("Downloading", fw.owner, "nina-fw", r.Version, a.Name)
	data, err := get(a.URL)
	if err != nil {
		return "", err
	}
	if err := a.verify(data); err != nil {
		return "", fmt.Errorf("%s: %w", a.Name, err)
	}
	if a.Digest == "" {
		fmt.Println("This release has no SHA-256 to check, only the size was checked")
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	file := filepath.Join(dir, fw.owner+"-"+filepath.Base(r.Version)+"-"+filepath.Base(a.Name))
	return file, os.WriteFile(file, data, 0o644)
}

func get(url string) ([]byte, error) {
	client := http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get %s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func (a asset) verify(data []byte) error {
	if int64(len(data)) != a.Size {
		return fmt.Errorf("size is %d, expected %d", len(data), a.Size)
	}
	if a.Digest == "" {
		return nil
	}
	want, ok := strings.CutPrefix(a.Digest, "sha256:")
	if !ok {
		return fmt.Errorf("unknown digest %s", a.Digest)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("SHA-256 is %s, expected %s", got, want)
	}
	return nil
}

// checkImage checks that data has an ESP32 bootloader at 0x1000, as a full flash image does.
// https://docs.espressif.com/projects/esptool/en/latest/esp32/advanced-topics/firmware-image-format.html
func checkImage(data []byte) error {
	if len(data) <= 0x1000 || data[0x1000] != 0xE9 {
		return errors.New("not a full ESP32 flash image")
	}
	return nil
}
