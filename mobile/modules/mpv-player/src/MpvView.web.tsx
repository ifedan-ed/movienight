// The web build (only for checking screens in a browser) has no mpv: a black
// box whose methods do nothing, so the player route still loads there. On
// the web, people use the website's own player.
import { useImperativeHandle } from "react";
import { View } from "react-native";

import type { MpvHandle } from "./types";
import type { MpvViewProps } from "./MpvView";

const none = () => Promise.resolve();

export function MpvView({ ref, style, onError }: MpvViewProps) {
  useImperativeHandle(ref, (): MpvHandle => ({
    load: () => { onError?.("This player runs in the app"); return none(); },
    play: none, pause: none, seek: none, setAudioTrack: none, setSubtitleTrack: none, addSubtitle: none,
    setSubtitleDelay: none, setSubtitleScale: none, setSpeed: none, setAspect: none, setPanscan: none,
    setZoom: none, setKeepAspect: none, setChapter: none, stop: none, command: none, setProperty: none,
  }), [onError]);
  return <View style={[{ backgroundColor: "#000" }, style]} />;
}

export type { MpvViewProps };
