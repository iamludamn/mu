package ui

import (
	"math"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

const (
	keySoundOff     = "Off"
	keySoundThocky  = "Thocky"
	keySoundCreamy  = "Creamy"
	keySoundTactile = "Tactile"
)

var keySoundNames = []string{
	keySoundOff,
	keySoundThocky,
	keySoundCreamy,
	keySoundTactile,
}

func keySoundNamed(name string) string {
	for _, candidate := range keySoundNames {
		if candidate == name {
			return candidate
		}
	}
	return keySoundOff
}

type keySoundKind int

const (
	keyNormal keySoundKind = iota
	keySpace
	keyEnter
	keyBackspace
)

const (
	soundSampleRate = 48000
	soundVariants   = 4
)

type keySoundBank struct {
	normal    [soundVariants]*audio.Sound
	space     [soundVariants]*audio.Sound
	enter     [soundVariants]*audio.Sound
	backspace [soundVariants]*audio.Sound
}

var (
	soundBanksMu sync.Mutex
	soundBanks   = map[string]*keySoundBank{}
	soundSeq     atomic.Uint64
)

func (b *keySoundBank) pick(kind keySoundKind) *audio.Sound {
	i := int(soundSeq.Add(1) % soundVariants)
	switch kind {
	case keySpace:
		return b.space[i]
	case keyEnter:
		return b.enter[i]
	case keyBackspace:
		return b.backspace[i]
	default:
		return b.normal[i]
	}
}

func loadSoundBank(name string) *keySoundBank {
	if name == "" || name == keySoundOff {
		return nil
	}
	soundBanksMu.Lock()
	defer soundBanksMu.Unlock()
	if b, ok := soundBanks[name]; ok {
		return b
	}
	b := buildSoundBank(name)
	soundBanks[name] = b
	return b
}

func buildSoundBank(name string) *keySoundBank {
	var b keySoundBank
	pans := [soundVariants]float64{-0.18, -0.05, 0.06, 0.18}
	pitches := [soundVariants]float64{0.96, 0.99, 1.02, 1.05}
	for i := range soundVariants {
		b.normal[i] = synthesizeKeySound(name, keyNormal, pitches[i], pans[i], uint64(i+1))
		b.space[i] = synthesizeKeySound(name, keySpace, pitches[i]*0.76, pans[i]*0.4, uint64(i+11))
		b.enter[i] = synthesizeKeySound(name, keyEnter, pitches[i]*0.84, 0.22, uint64(i+21))
		b.backspace[i] = synthesizeKeySound(name, keyBackspace, pitches[i]*0.88, 0.24, uint64(i+31))
	}
	return &b
}

type keySoundEngine struct {
	lastAt     time.Time
	generation atomic.Uint64
	onPlay     func(name string, kind keySoundKind)
}

type keySoundRequest struct {
	name       string
	kind       keySoundKind
	engine     *keySoundEngine
	generation uint64
	expires    time.Time
}

var (
	keySoundQueue = make(chan keySoundRequest, 4)
	startSound    sync.Once
)

func queueKeySound(request keySoundRequest) {
	startSound.Do(func() {
		go func() {
			for request := range keySoundQueue {
				if !request.current() {
					continue
				}
				bank := loadSoundBank(request.name)
				if request.engine != nil && bank != nil && request.current() {
					bank.pick(request.kind).Play()
				}
			}
		}()
	})
	// Typing feedback expires quickly. A busy mixer must never delay editing
	// or accumulate a queue of clicks that arrive after the user stops.
	select {
	case keySoundQueue <- request:
	default:
	}
}

func (r keySoundRequest) current() bool {
	return r.engine == nil || r.engine.generation.Load() == r.generation &&
		(r.expires.IsZero() || time.Now().Before(r.expires))
}

func (e *keySoundEngine) enqueue(name string, kind keySoundKind, expires time.Time) {
	queueKeySound(keySoundRequest{name: name, kind: kind, engine: e, generation: e.generation.Load(), expires: expires})
}

func (e *keySoundEngine) play(name string, kind keySoundKind) {
	if name == "" || name == keySoundOff {
		return
	}
	now := time.Now()
	if !e.lastAt.IsZero() && now.Sub(e.lastAt) < 8*time.Millisecond {
		return
	}
	e.lastAt = now
	if e.onPlay != nil {
		e.onPlay(name, kind)
		return
	}
	e.enqueue(name, kind, now.Add(100*time.Millisecond))
}

func (e *keySoundEngine) preview(name string) {
	if name == "" || name == keySoundOff {
		return
	}
	if e.onPlay != nil {
		e.onPlay(name, keyNormal)
		return
	}
	e.enqueue(name, keyNormal, time.Time{})
}

func (a *App) setKeySound(name string) {
	a.keySound = keySoundNamed(name)
	a.sound.generation.Add(1)
	a.sound.preview(a.keySound)
}

func (a *App) playKeySound(kind keySoundKind) {
	a.sound.play(a.keySound, kind)
}

func keySoundForText(s string) keySoundKind {
	switch s {
	case " ":
		return keySpace
	case "\n", "\r", "\r\n":
		return keyEnter
	default:
		return keyNormal
	}
}

func (a *App) playInputSound(ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputText:
		if ev.Text != "" {
			a.playKeySound(keySoundForText(ev.Text))
		}
	case ui.InputKeyDown:
		if ev.Mods != 0 && ev.Mods != ui.Shift {
			return
		}
		switch ev.Key {
		case ui.KeyEnter:
			a.playKeySound(keyEnter)
		case ui.KeyBackspace, ui.KeyDelete:
			a.playKeySound(keyBackspace)
		case ui.KeyTab:
			a.playKeySound(keySpace)
		}
	case ui.InputCommand:
		switch ev.Text {
		case "newline":
			a.playKeySound(keyEnter)
		case "delete":
			a.playKeySound(keyBackspace)
		}
	}
}

type biquad struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     float64
}

func newBandpass(freq, q float64) biquad {
	w0 := 2 * math.Pi * min(freq, soundSampleRate*0.45) / soundSampleRate
	alpha := math.Sin(w0) / (2 * max(0.1, q))
	a0 := 1 + alpha
	return biquad{
		b0: alpha / a0,
		b2: -alpha / a0,
		a1: -2 * math.Cos(w0) / a0,
		a2: (1 - alpha) / a0,
	}
}

func newLowpass(freq, q float64) biquad {
	w0 := 2 * math.Pi * min(freq, soundSampleRate*0.45) / soundSampleRate
	cos := math.Cos(w0)
	alpha := math.Sin(w0) / (2 * max(0.1, q))
	a0 := 1 + alpha
	return biquad{
		b0: (1 - cos) / 2 / a0,
		b1: (1 - cos) / a0,
		b2: (1 - cos) / 2 / a0,
		a1: -2 * cos / a0,
		a2: (1 - alpha) / a0,
	}
}

func (f *biquad) process(x float64) float64 {
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	f.x2, f.x1 = f.x1, x
	f.y2, f.y1 = f.y1, y
	return y
}

func addNoiseBurst(dst []float64, rng *rand.Rand, startSec, durSec, freq, q, lpFreq, gain float64) {
	start := int(startSec * soundSampleRate)
	n := int(durSec * soundSampleRate)
	if start >= len(dst) || n <= 0 {
		return
	}
	bp := newBandpass(freq, q)
	var lp biquad
	useLP := lpFreq > 0
	if useLP {
		lp = newLowpass(lpFreq, 0.707)
	}
	attack := max(1, int(0.0015*soundSampleRate))
	decayRate := math.Log(0.001) / float64(max(1, n-attack))
	for i := 0; i < n && start+i < len(dst); i++ {
		s := bp.process(rng.Float64()*2 - 1)
		if useLP {
			s = lp.process(s)
		}
		var env float64
		if i < attack {
			env = float64(i) / float64(attack)
		} else {
			env = math.Exp(decayRate * float64(i-attack))
		}
		dst[start+i] += s * env * gain
	}
}

func addBodySweep(dst []float64, startSec, durSec, f0, f1, gain float64, triangle bool) {
	start := int(startSec * soundSampleRate)
	n := int(durSec * soundSampleRate)
	if start >= len(dst) || n <= 0 {
		return
	}
	attack := max(1, int(0.002*soundSampleRate))
	decayRate := math.Log(0.001) / float64(max(1, n-attack))
	ratio := max(30, f1) / max(30, f0)
	var phase float64
	for i := 0; i < n && start+i < len(dst); i++ {
		t := float64(i) / float64(n)
		freq := f0 * math.Pow(ratio, t)
		phase += 2 * math.Pi * freq / soundSampleRate
		var wave float64
		if triangle {
			wave = (2 / math.Pi) * math.Asin(math.Sin(phase))
		} else {
			wave = math.Sin(phase)
		}
		var env float64
		if i < attack {
			env = float64(i) / float64(attack)
		} else {
			env = math.Exp(decayRate * float64(i-attack))
		}
		dst[start+i] += wave * env * gain
	}
}

func synthesizeKeySound(name string, kind keySoundKind, pitch, pan float64, seed uint64) *audio.Sound {
	const totalSec = 0.095
	frames := int(totalSec * soundSampleRate)
	mono := make([]float64, frames)
	rng := rand.New(rand.NewPCG(seed*0x9e3779b97f4a7c15+1, uint64(kind)*0xbf58476d1ce4e5b9+7))

	switch name {
	case keySoundThocky:
		addBodySweep(mono, 0, 0.042, 215*pitch, 72*pitch, 0.56, false)
		addNoiseBurst(mono, rng, 0, 0.028, 480*pitch, 1.4, 1100, 0.55)
		addNoiseBurst(mono, rng, 0, 0.010, 1350*pitch, 2.4, 2200, 0.16)
		// Subtle top-out release whisper
		addNoiseBurst(mono, rng, 0.044, 0.014, 950*pitch, 2.0, 1800, 0.08)
	case keySoundCreamy:
		addBodySweep(mono, 0, 0.036, 330*pitch, 128*pitch, 0.44, true)
		addNoiseBurst(mono, rng, 0, 0.024, 860*pitch, 1.8, 1850, 0.48)
		addNoiseBurst(mono, rng, 0.002, 0.012, 1900*pitch, 2.2, 3000, 0.18)
		addNoiseBurst(mono, rng, 0.042, 0.014, 1250*pitch, 2.0, 2300, 0.08)
	case keySoundTactile:
		addNoiseBurst(mono, rng, 0, 0.009, 2100*pitch, 3.0, 0, 0.28)
		addBodySweep(mono, 0.004, 0.028, 390*pitch, 145*pitch, 0.34, true)
		addNoiseBurst(mono, rng, 0.004, 0.020, 1200*pitch, 1.8, 2600, 0.38)
		addNoiseBurst(mono, rng, 0.044, 0.013, 1650*pitch, 2.0, 3000, 0.08)
	}

	const masterGain = 0.68
	leftGain := math.Sqrt((1 - pan) * 0.5)
	rightGain := math.Sqrt((1 + pan) * 0.5)
	stereo := make([]float32, frames*2)
	for i, s := range mono {
		v := math.Tanh(s * masterGain)
		stereo[i*2] = float32(v * leftGain)
		stereo[i*2+1] = float32(v * rightGain)
	}
	return audio.NewSound(soundSampleRate, 2, stereo)
}
