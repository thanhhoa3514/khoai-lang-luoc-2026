import AVFoundation

/// Soft sound effects, synthesised at launch so there are no audio assets to license (design/04 §3: short sounds,
/// no voices). `.ambient` keeps the silent switch and any music the player has on. Off in Settings, off in UI tests.
@MainActor
final class Sound {
    static let shared = Sound()
    static let enabledKey = "sound.enabled"

    enum Cue: CaseIterable {
        /// A resident moved in and nobody minds.
        case place
        /// The mover is happy with every rule they said.
        case happy
        /// Someone is upset by the move.
        case upset
        /// Everyone is happy: the building lights up.
        case win
        /// A cross in notes mode.
        case note
    }

    private let engine = AVAudioEngine()
    private let player = AVAudioPlayerNode()
    private let format = AVAudioFormat(standardFormatWithSampleRate: 44_100, channels: 1)!
    private var buffers: [Cue: AVAudioPCMBuffer] = [:]
    private var ready = false

    var enabled: Bool { UserDefaults.standard.object(forKey: Self.enabledKey) as? Bool ?? true }

    func play(_ cue: Cue) {
        guard enabled, UITestConfig.current == nil else { return }
        if !ready { setUp() }
        guard ready, let b = buffers[cue] else { return }
        if !engine.isRunning { try? engine.start() } // stopped by an interruption (a call, Siri)
        guard engine.isRunning else { return }
        player.scheduleBuffer(b, at: nil, options: .interrupts)
        if !player.isPlaying { player.play() }
    }

    private func setUp() {
        try? AVAudioSession.sharedInstance().setCategory(.ambient, options: [.mixWithOthers])
        engine.attach(player)
        engine.connect(player, to: engine.mainMixerNode, format: format)
        engine.mainMixerNode.outputVolume = 0.5
        do { try engine.start() } catch { return }
        for c in Cue.allCases { buffers[c] = render(notes(c)) }
        ready = true
    }

    /// (frequency Hz, start s, length s, loudness 0…1)
    private func notes(_ c: Cue) -> [(Double, Double, Double, Double)] {
        switch c {
        case .place: return [(659.3, 0, 0.18, 0.5)]                                   // E5
        case .happy: return [(523.3, 0, 0.22, 0.45), (784.0, 0.09, 0.3, 0.45)]          // C5 G5
        case .upset: return [(293.7, 0, 0.3, 0.35), (246.9, 0.14, 0.4, 0.35)]           // D4 B3, low and soft
        case .win: return [(523.3, 0, 0.7, 0.4), (659.3, 0.12, 0.7, 0.4), (784.0, 0.24, 0.7, 0.4), (1046.5, 0.36, 0.9, 0.4)]
        case .note: return [(1318.5, 0, 0.06, 0.18)]                                  // a light tick
        }
    }

    /// Marimba-like: a sine plus a quiet 4th partial, fast attack, exponential decay.
    private func render(_ notes: [(Double, Double, Double, Double)]) -> AVAudioPCMBuffer? {
        let rate = format.sampleRate
        let total = notes.map { $0.1 + $0.2 }.max() ?? 0
        let frames = AVAudioFrameCount(total * rate) + 1
        guard let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: frames), let out = buf.floatChannelData?[0] else { return nil }
        buf.frameLength = frames
        for i in 0..<Int(frames) { out[i] = 0 }
        for (f, start, len, amp) in notes {
            let s0 = Int(start * rate), n = Int(len * rate)
            for i in 0..<n where s0 + i < Int(frames) {
                let t = Double(i) / rate
                let env = min(1, t / 0.005) * exp(-t * 6 / len)
                let v = sin(2 * .pi * f * t) + 0.25 * sin(2 * .pi * f * 4 * t) * exp(-t * 30)
                out[s0 + i] += Float(amp * env * v * 0.5)
            }
        }
        return buf
    }
}
