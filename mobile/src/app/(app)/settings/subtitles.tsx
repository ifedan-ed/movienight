// Subtitles: the language and when subtitles show by themselves, the same
// settings as the website's (Profile → Subtitles). Every player of Movie
// Night's starts a play with them, and Download subtitles searches in the
// language first.
import { useState } from "react";
import { Pressable, ScrollView, StyleSheet, Text, View } from "react-native";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { router } from "expo-router";
import { SafeAreaView } from "react-native-safe-area-context";

import { Icon } from "@/components/Icon";
import { ErrorBox, Loading, tap, useToast } from "@/components/ui";
import { api } from "@/lib/api";
import { colors, gutter } from "@/lib/theme";
import type { SubtitlePrefs } from "@/lib/types";

// The website's list (web/static/js/views/subtitles.js), ISO 639-2 codes.
const LANGS: [string, string][] = [["eng", "English"], ["spa", "Spanish"], ["fre", "French"], ["ger", "German"], ["por", "Portuguese"],
  ["ita", "Italian"], ["dut", "Dutch"], ["swe", "Swedish"], ["dan", "Danish"], ["nor", "Norwegian"], ["fin", "Finnish"],
  ["pol", "Polish"], ["tur", "Turkish"], ["gre", "Greek"], ["ara", "Arabic"], ["heb", "Hebrew"], ["hin", "Hindi"],
  ["jpn", "Japanese"], ["kor", "Korean"], ["chi", "Chinese"]];
// When subtitles show, as Kodi's setting has it.
const MODES: [SubtitlePrefs["subtitle_mode"], string][] = [["off", "Off"], ["foreign", "Forced and foreign audio"], ["always", "Always"]];

export default function Subtitles() {
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery({ queryKey: ["subtitle-prefs"], queryFn: () => api.get<SubtitlePrefs>("/api/v1/me/subtitles") });
  const d = q.data;
  // One change at a time; the answer is the settings as saved.
  const [saving, setSaving] = useState(false);
  const save = async (patch: Partial<SubtitlePrefs>) => {
    if (saving) return;
    setSaving(true);
    try {
      qc.setQueryData(["subtitle-prefs"], await api.put<SubtitlePrefs>("/api/v1/me/subtitles", patch));
    } catch (e: any) { toast(e.message, { error: true }); }
    setSaving(false);
  };
  const row = (key: string, label: string, on: boolean, onPress: () => void) => (
    <Pressable key={key} disabled={saving} onPress={() => { tap(); onPress(); }} style={st.row}
      accessibilityRole="radio" accessibilityState={{ checked: on }} testID={`subtitles-${key}`}>
      <Text style={[st.name, { flex: 1 }]}>{label}</Text>
      {on ? <Icon name="check" size={20} color={colors.accent} /> : null}
    </Pressable>
  );
  return (
    <SafeAreaView edges={["top"]} style={{ flex: 1, backgroundColor: colors.bg }}>
      <View style={st.head}>
        <Pressable onPress={() => router.back()} style={st.back} accessibilityLabel="Back"><Icon name="left" /></Pressable>
        <Text style={st.h1}>Subtitles</Text>
      </View>
      <ScrollView contentContainerStyle={{ padding: gutter, paddingBottom: 60 }}>
        {q.error ? <ErrorBox message={(q.error as Error).message} /> : !d ? <Loading /> : (
          <>
            <Text style={st.label}>SHOW SUBTITLES</Text>
            {MODES.map(([mode, label]) => row(mode, label, d.subtitle_mode === mode, () => save({ subtitle_mode: mode })))}
            <Text style={[st.label, { marginTop: 22 }]}>LANGUAGE</Text>
            {LANGS.map(([code, label]) => row(code, label, d.subtitle_language === code, () => save({ subtitle_language: code })))}
          </>
        )}
      </ScrollView>
    </SafeAreaView>
  );
}

const st = StyleSheet.create({
  head: { flexDirection: "row", alignItems: "center", gap: 12, paddingHorizontal: gutter, paddingTop: 10 },
  back: { width: 44, height: 44, borderRadius: 22, backgroundColor: "rgba(255,255,255,0.07)", borderWidth: 1, borderColor: colors.line, alignItems: "center", justifyContent: "center" },
  h1: { color: colors.text, fontSize: 24, fontWeight: "800" },
  label: { color: colors.text3, fontSize: 12.5, fontWeight: "800", letterSpacing: 1, marginBottom: 4 },
  row: { flexDirection: "row", alignItems: "center", gap: 12, minHeight: 52, paddingVertical: 12, borderBottomWidth: 1, borderBottomColor: colors.line },
  name: { color: colors.text, fontSize: 16.5, fontWeight: "700" },
});
