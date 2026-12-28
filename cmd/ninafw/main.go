// Command ninafw downloads the nina-fw firmware for a board and writes it to
// the ESP32 on that board. See wifinina/README.md for how to use it.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	passthrough = "tinygo.org/x/drivers/examples/wifinina/passthrough"
	espflasher  = "tinygo.org/x/espflasher@v0.10.0"
)

func main() {
	log.SetFlags(0)
	target := flag.String("target", "", "board to update: "+strings.Join(targetNames(), ", "))
	version := flag.String("version", "", "nina-fw release to use, or latest (default: "+arduinoVersion+" for Arduino, latest for Adafruit)")
	file := flag.String("file", "", "write this .bin file instead of downloading one")
	dir := flag.String("dir", "build", "directory for downloaded files")
	port := flag.String("port", "", "serial port of the board (default: find it)")
	download := flag.Bool("download", false, "only download the firmware")
	flag.Parse()

	if err := run(*target, *version, *file, *dir, *port, *download); err != nil {
		log.Fatal("ninafw: ", err)
	}
}

func run(target, version, file, dir, port string, download bool) error {
	fw, ok := targets[target]
	if !ok {
		return fmt.Errorf("unknown target %q, use one of: %s", target, strings.Join(targetNames(), ", "))
	}
	if download && file != "" {
		return errors.New("-download and -file cannot be used together")
	}

	if version == "" {
		version = fw.version
	}
	if file == "" {
		var err error
		if file, err = fetch(fw, version, dir); err != nil {
			return err
		}
		fmt.Println("Saved", file)
	}
	if download {
		return nil
	}

	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := checkImage(data); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}

	fmt.Println("Flashing the passthrough program to the", target)
	args := []string{"flash", "-target", target}
	if port != "" {
		args = append(args, "-port", port)
	}
	if err := command("tinygo", append(args, passthrough)...); err != nil {
		return err
	}
	if port, err = waitForPort(target, port); err != nil {
		return err
	}

	// The passthrough has already started the bootloader and only runs at 115200 baud.
	fmt.Println("Writing", file, "to the ESP32 on", port)
	return command("go", "run", espflasher, "write-flash", "-port", port, "-chip", "esp32",
		"-baud", "115200", "-reset", "no-reset", "-after", "no-reset", "0x0", file)
}

func command(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, args[0], err)
	}
	return nil
}

// waitForPort waits for the board to restart and returns its serial port.
func waitForPort(target, port string) (string, error) {
	for start := time.Now(); time.Since(start) < 20*time.Second; time.Sleep(500 * time.Millisecond) {
		out, err := exec.Command("tinygo", "ports").Output()
		if err != nil {
			return "", fmt.Errorf("tinygo ports: %w", err)
		}
		if found := findPort(string(out), target, port); found != "" {
			// Give the system time to set the permissions of the port.
			time.Sleep(2 * time.Second)
			return found, nil
		}
	}
	return "", errors.New("the board did not come back after flashing, try the -port flag")
}

// findPort looks in the output of "tinygo ports" for port, or for target if port is empty.
func findPort(ports, target, port string) string {
	for _, line := range strings.Split(ports, "\n") {
		fields := strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' || r == ',' })
		if len(fields) == 0 {
			continue
		}
		if port != "" {
			if fields[0] == port {
				return port
			}
			continue
		}
		for _, f := range fields[1:] {
			if f == target {
				return fields[0]
			}
		}
	}
	return ""
}
