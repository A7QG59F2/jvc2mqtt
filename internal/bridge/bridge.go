// Package bridge is jvc2mqtt: the JVC KD-SX38MBT as Home Assistant entities over MQTT. A port of
// bridge/jvc2mqtt.py that keeps its settings, topics and entities, so Home Assistant can't tell them apart.
//
// It holds the radio's JVC Remote link (RFCOMM, PROTOCOL.md): answers the hello, ACKs every frame, sets
// the radio's clock on connect and hourly, reconnects when the link drops, and maps MQTT Discovery
// entities to the radio's settings.
package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/HomeAssDonkey/jvc2mqtt/internal/jvc"
)

const (
	clockEvery     = time.Hour   // re-set the radio's clock (drift, DST)
	eqSaveDelay    = time.Second // band edits are gathered, then saved together (one 3d 05)
	volumeStepWait = time.Second // wait for the radio's 12 04 after each Vol± key
	VolumeMax      = 50          // the radio's top (AMP GAIN High Power; Low Power stops it at 30)
	connectTimeout = 8 * time.Second
)

// PercentToVolume maps 0–100 to the radio's 0–VolumeMax; any percent above 0 is at least the first step.
func PercentToVolume(percent float64) int {
	percent = math.Max(0, math.Min(100, percent))
	if percent < 0.5 {
		return 0
	}
	return max(1, int(percent*VolumeMax/100+0.5))
}

func VolumeToPercent(v int) int { return int(float64(v)*100/VolumeMax + 0.5) }

// Paths are where the bridge keeps its files.
type Paths struct {
	Conf, MQTTPassword, State string
}

// Dialer opens the link to the radio; tests replace it.
type Dialer func(mac string, channel int, adapter string) (Conn, error)

func dialRadio(mac string, channel int, adapter string) (Conn, error) {
	addr, err := AdapterAddress(adapter) // looked up every time: an adapter can be replugged
	if err != nil {
		return nil, err
	}
	return DialRFCOMM(mac, channel, addr, connectTimeout)
}

type entity struct {
	key, comp       string
	settable, radio bool
	cfg             map[string]any
}

type command struct{ key, val string }

type Bridge struct {
	conf                                 Conf
	paths                                Paths
	dial                                 Dialer
	mac, adapter                         string
	channel                              int
	reconnect                            time.Duration
	prefix, disc, obj, base, uid, client string

	entities []entity
	byKey    map[string]*entity
	mq       mqtt.Client
	cmds     chan command

	mu           sync.Mutex
	state        map[string]string
	stateOrder   []string
	volumeTarget *int // newest volume asked for; a step run follows it as it moves
	percentAsked *int // newest volume_percent asked for, shown as asked
	linkUp       atomic.Bool
	linkEnabled  atomic.Bool

	// The session's own, touched only on its goroutine.
	link           *link
	volume         *int
	volumeN        int
	volumeStepping bool
	fb             *[2]int
	eq             *jvc.EQ
	eqDirtyAt      time.Time
}

var objRE = regexp.MustCompile(`[^a-z0-9_]`)

// New reads the settings. dial nil is the real radio.
func New(paths Paths, dial Dialer) (*Bridge, error) {
	c := ReadConf(paths.Conf)
	b := &Bridge{conf: c, paths: paths, dial: dial, cmds: make(chan command, 256), state: map[string]string{}}
	if b.dial == nil {
		b.dial = dialRadio
	}
	b.mac = c["JVC_MAC"]
	if !macRE.MatchString(b.mac) {
		return nil, fmt.Errorf("JVC_MAC is not set in %s", paths.Conf)
	}
	b.channel, _ = strconv.Atoi(c.Get("JVC_CHANNEL", "16"))
	b.adapter = c.Get("BT_ADAPTER", "hci0")
	r, _ := strconv.Atoi(c.Get("RADIO_RECONNECT_SECONDS", "15"))
	b.reconnect = time.Duration(max(5, r)) * time.Second
	b.prefix = strings.Trim(c.Get("MQTT_PREFIX", "jvc2mqtt"), "/")
	b.disc = strings.Trim(c.Get("HA_DISCOVERY_PREFIX", "homeassistant"), "/")
	b.obj = objRE.ReplaceAllString(strings.ToLower(c.Get("RADIO_ENTITY_PREFIX", "car_radio")), "_")
	b.base = b.prefix + "/" + b.obj
	b.uid = "jvc2mqtt_" + strings.ToLower(strings.ReplaceAll(b.mac, ":", ""))
	host, _ := os.Hostname()
	b.client = "jvc2mqtt-" + host
	b.linkEnabled.Store(b.loadState())
	b.makeEntities()
	b.mq = b.mqttClient()
	return b, nil
}

// ── persistent bits ─────────────────────────────────────────────────────────

func (b *Bridge) loadState() bool {
	var s struct {
		Link *bool `json:"link"`
	}
	raw, err := os.ReadFile(b.paths.State)
	if err != nil || json.Unmarshal(raw, &s) != nil || s.Link == nil {
		return true
	}
	return *s.Link
}

func (b *Bridge) saveState() {
	_ = os.MkdirAll(filepath.Dir(b.paths.State), 0o755)
	raw, _ := json.Marshal(map[string]bool{"link": b.linkEnabled.Load()})
	if err := os.WriteFile(b.paths.State, raw, 0o644); err != nil {
		log.Printf("can't save %s: %v", b.paths.State, err)
	}
}

// ── entities ────────────────────────────────────────────────────────────────

func (b *Bridge) makeEntities() {
	b.byKey = map[string]*entity{}
	add := func(key, comp, name string, settable, radio bool, cfg map[string]any) {
		if cfg == nil {
			cfg = map[string]any{}
		}
		cfg["name"] = name
		b.entities = append(b.entities, entity{key, comp, settable, radio, cfg})
	}
	type m = map[string]any
	add("volume", "number", "Volume", true, true, m{"min": 0, "max": VolumeMax, "step": 1, "mode": "slider",
		"icon": "mdi:volume-high"})
	// The same volume as 0–100: Music Assistant sends a player's volume on that scale as it is.
	add("volume_percent", "number", "Volume percent", true, true, m{"min": 0, "max": 100, "step": 1,
		"mode": "slider", "unit_of_measurement": "%", "icon": "mdi:volume-high"})
	add("fader", "number", "Fader", true, true, m{"min": -15, "max": 15, "step": 1, "mode": "slider",
		"icon": "mdi:car-seat", "entity_category": "config"})
	add("balance", "number", "Balance", true, true, m{"min": -15, "max": 15, "step": 1, "mode": "slider",
		"icon": "mdi:speaker-multiple", "entity_category": "config"})
	add("eq_preset", "select", "EQ preset", true, true, m{"options": jvc.EQPresets, "icon": "mdi:tune-vertical"})
	for i, band := range jvc.EQBands {
		add(fmt.Sprintf("eq_band_%02d", i+1), "number", "EQ "+band, true, true, m{"min": -9, "max": 9, "step": 1,
			"mode": "slider", "unit_of_measurement": "dB", "icon": "mdi:equalizer", "entity_category": "config"})
	}
	add("loudness", "select", "Loudness", true, true, m{"options": jvc.Loudness, "icon": "mdi:volume-plus",
		"entity_category": "config"})
	add("bass_boost", "select", "Bass boost", true, true, m{"options": jvc.BassBoost, "icon": "mdi:speaker",
		"entity_category": "config"})
	add("bass_extend", "switch", "Bass extend", true, true, m{"icon": "mdi:speaker-wireless", "entity_category": "config"})
	var sources []string
	for _, s := range jvc.Sources {
		sources = append(sources, s.Name)
	}
	add("source", "select", "Source", true, true, m{"options": sources, "icon": "mdi:import"})
	add("tuner", "sensor", "Tuner frequency", false, true, m{"icon": "mdi:radio"})
	add("rds", "sensor", "RDS text", false, true, m{"icon": "mdi:card-text-outline"})
	add("title", "sensor", "Track title", false, true, m{"icon": "mdi:music"})
	add("artist", "sensor", "Track artist", false, true, m{"icon": "mdi:account-music"})
	add("remote_link", "switch", "Remote link", true, false, m{"icon": "mdi:bluetooth-connect", "entity_category": "config"})
	add("connected", "binary_sensor", "Connected", false, false, m{"device_class": "connectivity",
		"entity_category": "diagnostic"})
	for i := range b.entities {
		b.byKey[b.entities[i].key] = &b.entities[i]
	}
}

func (b *Bridge) entityID(e *entity) string { return e.comp + "." + b.obj + "_" + e.key }

func (b *Bridge) discovery() {
	dev := map[string]any{"identifiers": []string{b.uid}, "name": "Car Radio", "manufacturer": "JVC",
		"model": "KD-SX38MBT", "connections": [][]string{{"bluetooth", strings.ToLower(b.mac)}}}
	for i := range b.entities {
		e := &b.entities[i]
		c := map[string]any{}
		for k, v := range e.cfg {
			c[k] = v
		}
		avail := []map[string]string{{"topic": b.base + "/status"}}
		if e.radio {
			avail = append(avail, map[string]string{"topic": b.base + "/radio"})
		}
		c["unique_id"] = b.uid + "_" + e.key
		c["default_entity_id"] = b.entityID(e)
		c["state_topic"] = b.base + "/" + e.key
		c["device"] = dev
		c["availability_mode"] = "all"
		c["availability"] = avail
		if e.settable {
			c["command_topic"] = b.base + "/" + e.key + "/set"
		}
		if e.comp == "switch" || e.comp == "binary_sensor" {
			c["payload_on"], c["payload_off"] = "ON", "OFF"
		}
		raw, _ := json.Marshal(c)
		b.mq.Publish(fmt.Sprintf("%s/%s/%s/%s/config", b.disc, e.comp, b.uid, e.key), 0, true, raw)
	}
}

// ── MQTT ────────────────────────────────────────────────────────────────────

func (b *Bridge) mqttClient() mqtt.Client {
	port := b.conf.Get("MQTT_PORT", "1883")
	o := mqtt.NewClientOptions().AddBroker("tcp://"+b.conf.MQTTHost()+":"+port).SetClientID(b.client).
		SetKeepAlive(30*time.Second).SetAutoReconnect(true).SetConnectRetry(true).
		SetConnectRetryInterval(5*time.Second).SetMaxReconnectInterval(time.Minute).
		SetWill(b.base+"/status", "offline", 0, true).SetCleanSession(true).
		SetOnConnectHandler(b.onConnect).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) { log.Printf("MQTT connection lost: %v", err) })
	if user := b.conf["MQTT_USER"]; user != "" {
		o.SetUsername(user).SetPassword(readSecret(b.paths.MQTTPassword))
	}
	return mqtt.NewClient(o)
}

func (b *Bridge) onConnect(c mqtt.Client) {
	log.Print("MQTT connected")
	c.Subscribe(b.base+"/+/set", 0, b.onMessage)
	c.Subscribe(b.disc+"/status", 0, b.onMessage) // HA restarted → send discovery again
	b.discovery()
	c.Publish(b.base+"/status", 0, true, "online")
	if b.linkUp.Load() {
		b.publishRaw("radio", "online")
	} else {
		b.publishRaw("radio", "offline")
	}
	b.mu.Lock()
	keys := slices.Clone(b.stateOrder)
	vals := make([]string, len(keys))
	for i, k := range keys {
		vals[i] = b.state[k]
	}
	b.mu.Unlock()
	for i, k := range keys {
		c.Publish(b.base+"/"+k, 0, true, vals[i])
	}
	b.publish("remote_link", onOff(b.linkEnabled.Load()))
	b.publish("connected", onOff(b.linkUp.Load()))
}

func onOff(v bool) string {
	if v {
		return "ON"
	}
	return "OFF"
}

func (b *Bridge) onMessage(_ mqtt.Client, msg mqtt.Message) {
	payload := strings.TrimSpace(strings.ToValidUTF8(string(msg.Payload()), "\uFFFD"))
	if msg.Topic() == b.disc+"/status" {
		if string(msg.Payload()) == "online" {
			b.discovery()
		}
		return
	}
	key := strings.TrimSuffix(strings.TrimPrefix(msg.Topic(), b.base+"/"), "/set")
	if key == "volume" || key == "volume_percent" {
		// Only the newest target matters: a dragged slider sends many, and a step run already under way
		// turns toward the newest one instead of finishing each in turn.
		f, err := strconv.ParseFloat(strings.TrimSpace(string(msg.Payload())), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			log.Printf("bad value for %s: %q", key, msg.Payload())
			return
		}
		b.mu.Lock()
		if key == "volume" {
			b.percentAsked = nil
			t := max(0, min(VolumeMax, int(f)))
			b.volumeTarget = &t
		} else {
			t := PercentToVolume(f)
			p := max(0, min(100, int(f)))
			b.percentAsked, b.volumeTarget = &p, &t
		}
		target := *b.volumeTarget
		b.mu.Unlock()
		if b.linkUp.Load() {
			b.publishVolume(target) // HA (and screens) jump straight there
		}
		key = "volume"
	}
	if _, ok := b.byKey[key]; ok {
		select {
		case b.cmds <- command{key, payload}:
		default:
			log.Printf("too many commands queued; dropped %s", key)
		}
	}
}

// publishVolume is the radio's volume on both scales. The radio has half as many steps as the percent,
// so the percent asked for stays as asked while it means this volume (a slider set to 67 doesn't jump
// to 68).
func (b *Bridge) publishVolume(volume int) {
	b.mu.Lock()
	asked := b.percentAsked
	if asked == nil || PercentToVolume(float64(*asked)) != volume {
		b.percentAsked, asked = nil, nil
	}
	b.mu.Unlock()
	b.publish("volume", strconv.Itoa(volume))
	if asked == nil {
		b.publish("volume_percent", strconv.Itoa(VolumeToPercent(volume)))
	} else {
		b.publish("volume_percent", strconv.Itoa(*asked))
	}
}

func (b *Bridge) publish(key, v string) {
	b.mu.Lock()
	if _, ok := b.state[key]; !ok {
		b.stateOrder = append(b.stateOrder, key)
	}
	b.state[key] = v
	b.mu.Unlock()
	b.mq.Publish(b.base+"/"+key, 0, true, v)
}

func (b *Bridge) publishRaw(key, v string) { b.mq.Publish(b.base+"/"+key, 0, true, v) }

// ── radio → HA ──────────────────────────────────────────────────────────────

func (b *Bridge) onFrame(f jvc.Frame) {
	p := f.Payload
	switch {
	case f.Grp == 0x12 && f.Cmd == 0x04 && len(p) > 0:
		v := int(p[0])
		b.volume, b.volumeN = &v, b.volumeN+1
		if !b.volumeStepping {
			b.publishVolume(v)
		}
	case f.Grp == 0x12 && f.Cmd == 0x02:
		b.eqName(jvc.ASCIIField(p, 0))
	case f.Grp == 0x12 && f.Cmd == 0x01 && len(p) >= 3:
		name := fmt.Sprintf("%02x %02x", p[1], p[2])
		for _, s := range jvc.Sources {
			if s.Hi == p[1] && s.Lo == p[2] {
				name = s.Name
			}
		}
		b.publish("source", name)
		if len(p) > 4 {
			b.eqName(jvc.ASCIIField(p, 4))
		}
	case f.Grp == 0x8C && f.Cmd == 0x01 && len(p) == 4:
		fr := int(p[2])<<8 | int(p[3])
		s := ""
		switch p[0] {
		case 2:
			s = fmt.Sprintf("FM %.1f MHz", float64(fr)/100)
		case 1:
			s = fmt.Sprintf("AM %d kHz", fr)
		}
		b.publish("tuner", s)
	case f.Grp == 0x5C && f.Cmd == 0x20 && len(p) > 1:
		b.publish("rds", jvc.ASCIIField(p, 1))
	case f.Grp == 0x5B && f.Cmd == 0x80:
		b.publish("title", jvc.TrackText(p))
	case f.Grp == 0x5B && f.Cmd == 0x81:
		b.publish("artist", jvc.TrackText(p))
	case f.Grp == 0x5D:
		b.settingReply(f.Cmd, p)
	}
}

func (b *Bridge) eqName(name string) {
	for _, n := range jvc.EQPresets {
		if strings.ReplaceAll(n, " ", "") == strings.ReplaceAll(name, " ", "") {
			b.publish("eq_preset", n)
			return
		}
	}
}

// settingReply takes the replies to the 'get' half of each setting (the 'set' replies are just [01]).
func (b *Bridge) settingReply(cmd byte, p []byte) {
	switch {
	case cmd == 0x0E && len(p) > 0 && int(p[0]) < len(jvc.EQPresets):
		b.publish("eq_preset", jvc.EQPresets[p[0]])
	case cmd == 0x0B:
		if fader, balance, ok := jvc.FaderBalanceFrom(p); ok {
			b.fb = &[2]int{fader, balance}
			b.publish("fader", strconv.Itoa(fader))
			b.publish("balance", strconv.Itoa(balance))
		} else {
			log.Printf("fader/balance reply not understood: [% x]", p)
		}
	case cmd == 0x04:
		eq, err := jvc.ParseEQ(p)
		if err != nil {
			log.Printf("EQ bands: %v [% x]", err, p)
			return
		}
		b.eq = eq
		if b.eqDirtyAt.IsZero() {
			for i := range 13 {
				b.publish(fmt.Sprintf("eq_band_%02d", i+1), strconv.Itoa(eq.DB(i)))
			}
		}
	case cmd == 0x4C && len(p) > 0 && int(p[0]) < len(jvc.Loudness):
		b.publish("loudness", jvc.Loudness[p[0]])
	case cmd == 0x49 && len(p) > 0 && int(p[0]) < len(jvc.BassBoost):
		b.publish("bass_boost", jvc.BassBoost[p[0]])
	case cmd == 0x40 && len(p) > 0:
		b.publish("bass_extend", onOff(p[0] != 0))
	}
}

// readSettings asks for every setting and returns how many the radio answered.
func (b *Bridge) readSettings() int {
	answered := 0
	for _, cmd := range []byte{0x0E, 0x0B, 0x04, 0x4C, 0x49, 0x40} {
		if b.link.request(0x3D, cmd, nil, rep(0x5D, cmd)) == nil {
			log.Printf("no reply to 3d %02x", cmd)
		} else {
			answered++
		}
	}
	return answered
}

// ── HA → radio ──────────────────────────────────────────────────────────────

func (b *Bridge) set(cmd byte, payload []byte, get byte) {
	ok := b.link.request(0x3D, cmd, payload, rep(0x5D, cmd))
	if ok == nil || (len(ok) > 0 && ok[0] != 1) {
		log.Printf("radio refused 3d %02x [% x]: %v", cmd, payload, ok)
	}
	b.link.request(0x3D, get, nil, rep(0x5D, get))
}

// number is Python's int(float(v)).
func number(v string) (int, error) {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("not a number")
	}
	return int(f), nil
}

func (b *Bridge) handle(key, val string) {
	if key == "remote_link" {
		b.linkEnabled.Store(strings.ToUpper(val) == "ON")
		b.saveState()
		b.publish("remote_link", onOff(b.linkEnabled.Load()))
		if !b.linkEnabled.Load() && b.link != nil {
			log.Print("remote link released (for the JVC Remote app)")
			panic(LinkDown{"released"})
		}
		return
	}
	if b.link == nil {
		return // entities are unavailable while the radio is away
	}
	bad := func() { log.Printf("bad value for %s: %q", key, val) }
	switch {
	case key == "volume":
		b.setVolume()
	case key == "fader" || key == "balance":
		fader, balance := 0, 0
		if b.fb != nil {
			fader, balance = b.fb[0], b.fb[1]
		}
		v, err := number(val)
		if err != nil {
			bad()
			return
		}
		v = max(-15, min(15, v))
		if key == "fader" {
			fader = v
		} else {
			balance = v
		}
		b.set(0x0C, jvc.FaderBalancePayload(fader, balance), 0x0B)
	case key == "eq_preset" && slices.Contains(jvc.EQPresets, val):
		b.set(0x0F, []byte{byte(slices.Index(jvc.EQPresets, val))}, 0x0E)
	case strings.HasPrefix(key, "eq_band_"):
		if b.eq == nil {
			log.Print("EQ bands not read from the radio yet; ignoring")
			return
		}
		v, err := number(val)
		if err != nil {
			bad()
			return
		}
		i, _ := strconv.Atoi(key[len(key)-2:])
		b.eq.SetDB(i-1, max(-9, min(9, v)))
		b.publish(key, strconv.Itoa(b.eq.DB(i-1)))
		b.eqDirtyAt = time.Now()
	case key == "loudness" && slices.Contains(jvc.Loudness, val):
		b.set(0x4D, []byte{byte(slices.Index(jvc.Loudness, val))}, 0x4C)
	case key == "bass_boost" && slices.Contains(jvc.BassBoost, val):
		b.set(0x4A, []byte{byte(slices.Index(jvc.BassBoost, val))}, 0x49)
	case key == "bass_extend":
		on := byte(0)
		if strings.ToUpper(val) == "ON" {
			on = 1
		}
		b.set(0x41, []byte{on}, 0x40)
	case key == "source":
		for _, s := range jvc.Sources {
			if s.Name == val {
				b.link.request(0x11, 0x01, []byte{s.Hi, s.Lo}, nil)
			}
		}
	}
}

func (b *Bridge) saveEQ() {
	b.eqDirtyAt = time.Time{}
	log.Print("saving EQ bands")
	ok := b.link.request(0x3D, 0x05, b.eq.Payload(), rep(0x5D, 0x05))
	if ok == nil || (len(ok) > 0 && ok[0] != 1) {
		log.Printf("radio refused the EQ bands: %v", ok)
	}
	b.link.request(0x3D, 0x04, nil, rep(0x5D, 0x04))
	b.link.request(0x3D, 0x0E, nil, rep(0x5D, 0x0E))
}

func (b *Bridge) keyAndWait(key byte) bool {
	n := b.volumeN
	b.link.request(0x11, 0x05, []byte{key}, nil)
	end := time.Now().Add(volumeStepWait)
	for b.volumeN == n && time.Now().Before(end) {
		b.link.pump(50 * time.Millisecond)
	}
	return b.volumeN != n
}

func (b *Bridge) target() *int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.volumeTarget
}

// setVolume steps toward the target with Vol+/Vol−, checking each 12 04 report. The target is read again
// on every step, so a newer request steers the run already going. HA is shown the target while stepping
// and the radio's real volume at the end (e.g. 30 when AMP GAIN is Low Power).
func (b *Bridge) setVolume() {
	if b.target() == nil {
		return
	}
	b.volumeStepping = true
	defer func() {
		b.volumeStepping = false
		if b.volume != nil {
			b.publishVolume(*b.volume)
		}
	}()
	if b.volume == nil && !b.keyAndWait(jvc.KeyVolDown) { // learn where it is
		log.Print("radio didn't report its volume")
		return
	}
	for range 2*VolumeMax + 10 {
		t := *b.target()
		if *b.volume == t {
			return
		}
		key := byte(jvc.KeyVolDown)
		if *b.volume < t {
			key = jvc.KeyVolUp
		}
		if !b.keyAndWait(key) {
			log.Printf("radio stopped at volume %d (target %d)", *b.volume, t)
			v := *b.volume
			b.mu.Lock()
			b.volumeTarget = &v
			b.mu.Unlock()
			return
		}
	}
}

// ── session / main loop ─────────────────────────────────────────────────────

func (b *Bridge) setClock() {
	t := time.Now()
	b.link.request(0x3B, 0x35, []byte{byte(t.Weekday()), byte(t.Hour()), byte(t.Minute()), byte(t.Second())}, rep(0x5B, 0x35))
	b.link.request(0x3B, 0x37, []byte{byte(t.Year() / 100), byte(t.Year() % 100), byte(t.Month()), byte(t.Day())}, rep(0x5B, 0x37))
}

func (b *Bridge) session(ctx context.Context, c Conn) (err error) {
	b.link = newLink(c, b.onFrame)
	defer func() {
		if r := recover(); r != nil {
			ld, ok := r.(LinkDown)
			if !ok {
				panic(r)
			}
			err = ld
		}
		b.link.close()
		b.link = nil
		b.linkUp.Store(false)
		b.volume, b.eqDirtyAt, b.volumeStepping = nil, time.Time{}, false
		b.mu.Lock()
		b.volumeTarget, b.percentAsked = nil, nil
		b.mu.Unlock()
		b.publishRaw("radio", "offline")
		b.publish("connected", "OFF")
	}()
	end := time.Now().Add(5 * time.Second)
	for !b.link.hello && time.Now().Before(end) {
		b.link.pump(200 * time.Millisecond)
	}
	for _, cmd := range []byte{0x01, 0x34, 0x36} {
		b.link.request(0x3B, cmd, nil, rep(0x5B, cmd))
	}
	b.setClock()
	b.link.request(0x3B, 0x12, nil, rep(0x5B, 0x12))
	b.link.request(0x3B, 0x30, nil, rep(0x5B, 0x30))
	b.link.pump(3 * time.Second) // rest of the source list; commands sent during it are ignored
	if b.readSettings() == 0 {
		panic(LinkDown{"link open but the radio isn't answering; reconnecting (if this keeps happening, turn the radio off and on)"})
	}
	b.linkUp.Store(true)
	b.publishRaw("radio", "online")
	b.publish("connected", "ON")
	log.Print("radio connected")
	nextClock := time.Now().Add(clockEvery)
	for ctx.Err() == nil {
		select {
		case c := <-b.cmds:
			b.handle(c.key, c.val)
			continue
		default:
		}
		if !b.eqDirtyAt.IsZero() && time.Since(b.eqDirtyAt) > eqSaveDelay {
			b.saveEQ()
		}
		if time.Now().After(nextClock) {
			b.setClock()
			nextClock = time.Now().Add(clockEvery)
		}
		b.link.pump(100 * time.Millisecond)
	}
	return nil
}

// Run keeps the radio linked until ctx ends.
func (b *Bridge) Run(ctx context.Context) {
	b.mq.Connect()
	log.Printf("jvc2mqtt: radio %s ch %d, MQTT %s:%s, topics %s/…", b.mac, b.channel, b.conf.MQTTHost(),
		b.conf.Get("MQTT_PORT", "1883"), b.base)
	lastErr := ""
	for ctx.Err() == nil {
		if !b.linkEnabled.Load() {
			b.idle(ctx, time.Second)
			continue
		}
		c, err := b.dial(b.mac, b.channel, b.adapter)
		if err != nil {
			if err.Error() != lastErr {
				log.Printf("radio not reachable (%v); retrying every %s", err, b.reconnect)
				lastErr = err.Error()
			}
			b.idle(ctx, b.reconnect)
			continue
		}
		lastErr = ""
		if err := b.session(ctx, c); err != nil {
			log.Printf("radio: %v", err)
		}
		b.idle(ctx, 2*time.Second)
	}
	t := b.mq.Publish(b.base+"/status", 0, true, "offline")
	t.WaitTimeout(2 * time.Second)
	b.mq.Disconnect(500)
}

// idle waits, but still takes commands: only remote_link matters while the radio is away.
func (b *Bridge) idle(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			return
		case c := <-b.cmds:
			if c.key != "remote_link" {
				continue
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						if _, ok := r.(LinkDown); !ok {
							panic(r)
						}
					}
				}()
				b.handle(c.key, c.val)
			}()
			if b.linkEnabled.Load() {
				return
			}
		}
	}
}
