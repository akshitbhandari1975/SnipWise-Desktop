"""Regenerate agent/internal/platform/desktop/assets/capture.wav.

A soft two-note rising chime (C6 then G6): sine tones with a gentle second
harmonic, a 4 ms raised-cosine attack and an exponential decay, peaking at
-15 dBFS so it never startles. Run: python scripts/gen-capture-sound.py
"""
import math
import struct
import wave
from pathlib import Path

RATE = 44100
LENGTH = 0.46
PEAK = 0.18  # about -15 dBFS
NOTES = [  # (start seconds, frequency Hz, decay seconds, gain)
    (0.000, 1046.50, 0.10, 0.85),
    (0.080, 1567.98, 0.15, 1.00),
]


def tone(t, freq, decay):
    if t < 0:
        return 0.0
    attack = 0.004
    env = 0.5 - 0.5 * math.cos(math.pi * t / attack) if t < attack else 1.0
    env *= math.exp(-t / decay)
    phase = 2 * math.pi * freq * t
    return env * (math.sin(phase) + 0.16 * math.sin(2 * phase) + 0.04 * math.sin(3 * phase))


def main():
    frames = int(RATE * LENGTH)
    raw = []
    for i in range(frames):
        t = i / RATE
        raw.append(sum(gain * tone(t - start, freq, decay) for start, freq, decay, gain in NOTES))
    tail = int(RATE * 0.04)  # fade the last 40 ms so playback ends without a click
    for i in range(tail):
        raw[frames - tail + i] *= 1 - i / tail
    scale = PEAK / max(abs(v) for v in raw)
    out = Path(__file__).resolve().parent.parent / "agent/internal/platform/desktop/assets/capture.wav"
    with wave.open(str(out), "wb") as wav:
        wav.setnchannels(1)
        wav.setsampwidth(2)
        wav.setframerate(RATE)
        wav.writeframes(b"".join(struct.pack("<h", int(v * scale * 32767)) for v in raw))
    print(f"wrote {out} ({frames / RATE:.2f}s)")


if __name__ == "__main__":
    main()
