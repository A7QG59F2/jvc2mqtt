package bridge

import (
	"bufio"
	"os"
	"regexp"
	"strings"
)

var (
	confLine  = regexp.MustCompile(`^\s*([A-Z_][A-Z0-9_]*)="(.*)"\s*$`)
	escaped   = regexp.MustCompile(`\\(.)`)
	hostInURL = regexp.MustCompile(`^[a-z]+://\[?([^/:\]]+)`)
)

// Conf is the settings file: KEY="value" lines, as bridge/jvc2mqtt.py reads them.
type Conf map[string]string

func ReadConf(path string) Conf {
	c := Conf{}
	f, err := os.Open(path)
	if err != nil {
		return c
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if m := confLine.FindStringSubmatch(s.Text()); m != nil {
			c[m[1]] = escaped.ReplaceAllString(m[2], "$1")
		}
	}
	return c
}

func (c Conf) Get(key, or string) string {
	if v := c[key]; v != "" {
		return v
	}
	return or
}

// MQTTHost is MQTT_HOST, else the host in HA_API_URL (the Mosquitto app runs on HA), else homeassistant.local.
func (c Conf) MQTTHost() string {
	if c["MQTT_HOST"] != "" {
		return c["MQTT_HOST"]
	}
	if m := hostInURL.FindStringSubmatch(c["HA_API_URL"]); m != nil {
		return m[1]
	}
	return "homeassistant.local"
}

func readSecret(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
