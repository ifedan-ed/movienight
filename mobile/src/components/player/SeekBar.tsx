// The seek bar and the time, the only parts that follow the play second by
// second (lib/player/clock). Dragging shows where it would go and seeks once,
// on release, as the website's range input does (one seek, not one per
// move). After the release the clock holds the target until mpv is there
// (usePlayer's seekTo), so the knob stays where it was let go.
import { memo, useRef, useState } from "react";
import { StyleSheet, Text, View, type GestureResponderEvent, type LayoutChangeEvent } from "react-native";

import { type Clock, useClock } from "@/lib/player/clock";
import { clock as fmt } from "@/lib/player/logic";
import { colors } from "@/lib/theme";
import type { WatchChapter } from "@/lib/types";

export const SeekBar = memo(function SeekBar({ clock, chapters, onSeek, onActivity }: {
  clock: Clock; chapters: WatchChapter[]; onSeek: (t: number) => void; onActivity: () => void;
}) {
  const { position, duration, cached } = useClock(clock);
  const width = useRef(1);
  // The track's left edge on the page, found when the finger lands.
  // locationX is only trusted then: during a move React Native gives it
  // relative to whatever view is under the finger, and once the finger
  // leaves the bar (above it, past its end) the value jumps about, so the
  // knob leapt while dragging. pageX minus this edge is steady.
  const left = useRef(0);
  const [drag, setDrag] = useState<number | null>(null);
  const t = drag ?? position;
  const share = (v: number) => (duration > 0 ? Math.min(1, Math.max(0, v / duration)) : 0);
  const at = (e: GestureResponderEvent) => share(((e.nativeEvent.pageX - left.current) / width.current) * duration) * duration;

  return (
    <View style={st.row}>
      <Text style={st.time} testID="player-position">{fmt(t)}</Text>
      <View
        style={st.track}
        testID="player-seekbar"
        onLayout={(e: LayoutChangeEvent) => { width.current = Math.max(1, e.nativeEvent.layout.width); }}
        onStartShouldSetResponder={() => true}
        onMoveShouldSetResponder={() => true}
        onResponderTerminationRequest={() => false}
        onResponderGrant={(e) => { left.current = e.nativeEvent.pageX - e.nativeEvent.locationX; onActivity(); setDrag(at(e)); }}
        onResponderMove={(e) => { onActivity(); setDrag(at(e)); }}
        onResponderRelease={(e) => { onSeek(at(e)); setDrag(null); }}
        onResponderTerminate={() => setDrag(null)}
        accessibilityRole="adjustable"
        accessibilityLabel="Seek"
        accessibilityValue={{ min: 0, max: Math.round(duration), now: Math.round(t), text: fmt(t) }}
      >
        {/* No touches on the parts: locationX is then always the track's own. */}
        <View style={st.rail} pointerEvents="none">
          <View style={[st.cached, { width: `${share(cached) * 100}%` }]} />
          <View style={[st.played, { width: `${share(t) * 100}%` }]} />
          {duration > 0 ? chapters.filter((c) => c.start_s > 1 && c.start_s < duration - 1).map((c) => (
            <View key={c.start_s} style={[st.tick, { left: `${share(c.start_s) * 100}%` }]} />
          )) : null}
        </View>
        <View pointerEvents="none" style={[st.knob, { left: `${share(t) * 100}%` }, drag != null && st.knobOn]} />
      </View>
      <Text style={st.time} testID="player-duration">{duration ? fmt(duration) : "--:--"}</Text>
    </View>
  );
});

const st = StyleSheet.create({
  row: { flexDirection: "row", alignItems: "center", gap: 12 },
  time: { color: colors.text, fontSize: 13.5, fontWeight: "700", fontVariant: ["tabular-nums"], minWidth: 44, textAlign: "center" },
  // A tall touch area around a thin rail, so the thumb finds it.
  track: { flex: 1, height: 36, justifyContent: "center" },
  rail: { height: 4, borderRadius: 2, backgroundColor: "rgba(255,255,255,0.22)", overflow: "hidden" },
  cached: { position: "absolute", left: 0, top: 0, bottom: 0, backgroundColor: "rgba(255,255,255,0.35)" },
  played: { position: "absolute", left: 0, top: 0, bottom: 0, backgroundColor: colors.accent },
  tick: { position: "absolute", top: 0, bottom: 0, width: 2, marginLeft: -1, backgroundColor: "rgba(0,0,0,0.6)" },
  knob: { position: "absolute", width: 14, height: 14, borderRadius: 7, marginLeft: -7, backgroundColor: colors.accent },
  knobOn: { width: 20, height: 20, borderRadius: 10, marginLeft: -10 },
});
