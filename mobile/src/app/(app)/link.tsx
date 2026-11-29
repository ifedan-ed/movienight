// Profile → Sign in a TV: the code a Movie Night TV app (or a Kodi) shows,
// entered here, signs that TV in to this account, on the profile in use, as
// Jellyfin's Quick Connect does (lib/quickConnect). movienight://link?code=
// opens it with the code filled in; nothing is sent until Sign in is
// pressed, so a link alone never signs a TV in.
import { useState } from "react";
import { Pressable, StyleSheet, Text, TextInput, View } from "react-native";
import { router, useLocalSearchParams } from "expo-router";
import { SafeAreaView } from "react-native-safe-area-context";
import * as Haptics from "expo-haptics";

import { Icon } from "@/components/Icon";
import { Button } from "@/components/ui";
import { api } from "@/lib/api";
import { codeComplete, formatCode } from "@/lib/quickConnect";
import { caret, colors, gutter } from "@/lib/theme";
import type { PairConfirmOut } from "@/lib/types";

export default function LinkTV() {
  const params = useLocalSearchParams<{ code?: string }>();
  const [code, setCode] = useState(() => formatCode(params.code || ""));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);

  const go = async () => {
    if (!codeComplete(code) || busy) return;
    setBusy(true);
    setError(null);
    try {
      const r = await api.post<PairConfirmOut>("/api/v1/me/devices/pair", { code });
      Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success).catch(() => {});
      setDone(r.device);
    } catch (e) {
      setError((e instanceof Error && e.message) || "Something went wrong");
      Haptics.notificationAsync(Haptics.NotificationFeedbackType.Error).catch(() => {});
    }
    setBusy(false);
  };

  return (
    <SafeAreaView edges={["top"]} style={{ flex: 1, backgroundColor: colors.bg }}>
      <View style={st.head}>
        <Pressable onPress={() => router.back()} style={st.back} accessibilityRole="button" accessibilityLabel="Back"><Icon name="left" /></Pressable>
        <Text style={st.h1}>Sign in a TV</Text>
      </View>
      <View style={{ padding: gutter, gap: 14 }}>
        {done ? (
          <View style={st.done}>
            <Icon name="tickFill" size={48} color={colors.ok} />
            <Text style={st.device}>{done}</Text>
            <Text style={st.sub}>Signed in</Text>
            <Button label="Done" onPress={() => router.back()} style={{ alignSelf: "stretch", marginTop: 12 }} />
          </View>
        ) : (
          <>
            <TextInput {...caret}
              testID="link-code"
              style={st.input}
              value={code}
              onChangeText={(v) => { setCode(formatCode(v)); setError(null); }}
              placeholder="ABCD-2345"
              placeholderTextColor={colors.text3}
              autoCapitalize="characters"
              autoCorrect={false}
              spellCheck={false}
              autoComplete="off"
              autoFocus={!code}
              maxLength={9}
              returnKeyType="go"
              onSubmitEditing={go}
              accessibilityLabel="Code shown on the TV"
            />
            {error ? <Text style={st.err} accessibilityRole="alert">{error}</Text> : null}
            <Button kind="request" icon="tv" label="Sign in" testID="link-signin" busy={busy} disabled={!codeComplete(code)} onPress={go} />
          </>
        )}
      </View>
    </SafeAreaView>
  );
}

const st = StyleSheet.create({
  head: { flexDirection: "row", alignItems: "center", gap: 12, paddingHorizontal: gutter, paddingTop: 10 },
  back: { width: 44, height: 44, borderRadius: 22, backgroundColor: "rgba(255,255,255,0.07)", borderWidth: 1, borderColor: colors.line, alignItems: "center", justifyContent: "center" },
  h1: { color: colors.text, fontSize: 24, fontWeight: "800" },
  input: { height: 64, borderRadius: 14, backgroundColor: colors.surface, borderWidth: 1, borderColor: colors.line2, color: colors.text, fontSize: 28, fontWeight: "700", letterSpacing: 4, textAlign: "center", marginTop: 8 },
  err: { color: "#ffc2c2", fontSize: 15, padding: 12, borderRadius: 12, backgroundColor: "rgba(255,100,100,0.1)", borderWidth: 1, borderColor: "rgba(255,100,100,0.3)" },
  done: { alignItems: "center", paddingTop: 30, gap: 4 },
  device: { color: colors.text, fontSize: 21, fontWeight: "800", marginTop: 10, textAlign: "center" },
  sub: { color: colors.text3, fontSize: 15 },
});
