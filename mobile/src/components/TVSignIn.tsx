// The sign-in screen on Android TV, laid out as Jellyfin's TV app does:
//
//   left   a code to enter on a phone or the website (and a QR code that
//          opens the website's /link page with it), renewed by itself when
//          it runs out, as Jellyfin's Quick Connect. Nothing to type here;
//   right  the accounts signed in on this TV before, as tiles, and Password
//          for anyone else. A tile asks only for the password; Password
//          asks for both.
//
// What it fixes: the phone's one-column form (address, username, password,
// buttons) sat in the middle of the screen, taller than a TV's 540 points,
// so the TV's keyboard, which takes the lower half, covered the fields being
// typed into. Here every text field sits in the top half, one step at a
// time (the address alone, then the password alone), and the keyboard's
// Next and Done move on: Next to the password, Done signs in.
//
// The address is asked first only when the one kept is not a Movie Night
// (a new TV), and can be changed from the top corner.
import { useCallback, useEffect, useRef, useState } from "react";
import { ActivityIndicator, Alert, Pressable, StyleSheet, Text, TextInput, View, type TextInputProps } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import Svg, { Path, Rect } from "react-native-svg";

import { Avatar } from "@/components/Avatar";
import { Icon } from "@/components/Icon";
import { Button } from "@/components/ui";
import { ApiError, takeSignOutReason } from "@/lib/api";
import { normalizeServer, pollTVCode, signInMethods, signInWithPassword, startTVCode, type SignedIn } from "@/lib/auth";
import { setErrorReports } from "@/lib/errorReports";
import { forgetAccount, linkUrl, parseAccounts, qrPath, rememberAccount, shortHost, type KnownAccount } from "@/lib/quickConnect";
import { useSession } from "@/lib/session";
import { load, save } from "@/lib/storage";
import { caret, colors } from "@/lib/theme";
import { focusRing } from "@/lib/tv";
import type { PairStartOut, ProfilesOut, SignInMethodsOut } from "@/lib/types";

const ACCOUNTS_KEY = "tv-accounts";
// After a failed request for a code (no connection), ask again this long after.
const RETRY_MS = 5000;

type Step = { kind: "main" } | { kind: "address" } | { kind: "password"; account: KnownAccount | null };

export function TVSignIn() {
  const { server, setSignedIn } = useSession();
  const [srv, setSrv] = useState(server);
  // What the server answered, kept with its address so an answer for the
  // address before a change never shows. false: no Movie Night answered.
  const [answer, setAnswer] = useState<{ srv: string; methods: SignInMethodsOut | false } | null>(null);
  const methods = answer && answer.srv === srv ? answer.methods : null; // null: not answered yet
  const [step, setStep] = useState<Step>({ kind: "main" });
  const [accounts, setAccounts] = useState<KnownAccount[]>([]);
  const [why] = useState(takeSignOutReason); // the server's words, when it signed this TV out
  const signingIn = useRef(false);

  useEffect(() => { load(ACCOUNTS_KEY).then((raw) => setAccounts(parseAccounts(raw))).catch(() => {}); }, []);

  // What the server at srv offers; no answer means it isn't one (or is
  // down), and the address is asked for.
  useEffect(() => {
    const ctrl = new AbortController();
    signInMethods(srv, ctrl.signal).then((m) => {
      if (ctrl.signal.aborted) return;
      setAnswer({ srv, methods: m ?? false });
      setErrorReports(srv, !!m?.error_reports?.app);
    });
    return () => ctrl.abort();
  }, [srv]);

  // Signed in, by the code or a password: keep who it was for the tiles
  // (best effort: the account's own profile's name and picture), then in.
  const done = useCallback(async (res: SignedIn) => {
    if (signingIn.current) return;
    signingIn.current = true;
    let shown: KnownAccount = { server: srv, username: res.user, name: res.user, avatar: "", colour: "" };
    try {
      const r = await fetch(`${srv}/api/v1/profiles`, { headers: { Authorization: `Bearer ${res.token}`, Accept: "application/json" } });
      const p = r.ok ? ((await r.json()) as ProfilesOut) : null;
      const own = p?.items.find((x) => x.owner);
      if (own) shown = { ...shown, name: own.name, avatar: own.avatar, colour: own.colour };
    } catch { /* the tile shows the username */ }
    const next = rememberAccount(accounts, shown);
    await save(ACCOUNTS_KEY, JSON.stringify(next)).catch(() => {});
    // No "Signed in" toast: "Who's watching?" or Home follows at once and
    // shows who it is, and a toast there covered the profiles' names.
    await setSignedIn(srv, res.token, res.deviceId);
  }, [accounts, srv, setSignedIn]);

  const forget = (a: KnownAccount) => {
    Alert.alert(`Remove ${a.name} from this TV?`, undefined, [
      { text: "Cancel", style: "cancel" },
      { text: "Remove", style: "destructive", onPress: () => {
        const next = forgetAccount(accounts, a);
        setAccounts(next);
        save(ACCOUNTS_KEY, JSON.stringify(next)).catch(() => {});
      } },
    ]);
  };

  const ok = methods !== null && methods !== false;
  const askAddress = step.kind === "address" || methods === false;
  const here = accounts.filter((a) => a.server === srv);

  return (
    <SafeAreaView style={st.screen}>
      <View style={st.top}>
        <Text style={st.brand}>Movie Night</Text>
        {!askAddress ? (
          <Pressable onPress={() => setStep({ kind: "address" })} accessibilityRole="button" accessibilityLabel="Change address"
            style={({ focused }) => [st.host, focused && focusRing]}>
            <Icon name="globe" size={18} color={colors.text3} />
            <Text style={st.hostText}>{shortHost(srv)}</Text>
          </Pressable>
        ) : null}
      </View>
      {why ? <Text style={st.why}>{why}</Text> : null}
      {askAddress ? (
        <AddressStep initial={methods === false ? srv : shortHost(srv)} failed={methods === false}
          onDone={(next) => { setSrv(next); setStep({ kind: "main" }); }}
          onCancel={methods === false ? undefined : () => setStep({ kind: "main" })} />
      ) : !ok ? (
        <ActivityIndicator color={colors.accent} style={{ marginTop: 80 }} />
      ) : step.kind === "password" ? (
        <PasswordStep srv={srv} account={step.account} onDone={done} onBack={() => setStep({ kind: "main" })} />
      ) : (
        <View style={st.cols}>
          <CodePanel srv={srv} onSignedIn={done} />
          {methods.password ? (
            <View style={st.right}>
              <Text style={st.h2}>Accounts</Text>
              <View style={st.tiles}>
                {here.map((a, i) => (
                  <Tile key={a.username} label={a.name} preferred={i === 0} testID={`account-${a.username}`}
                    onPress={() => setStep({ kind: "password", account: a })} onLongPress={() => forget(a)}>
                    <Avatar name={a.name} avatar={a.avatar} colour={a.colour} size={92} />
                  </Tile>
                ))}
                <Tile label="Password" preferred={!here.length} testID="account-password" onPress={() => setStep({ kind: "password", account: null })}>
                  <View style={st.plainTile}><Icon name="key" size={38} color={colors.text2} /></View>
                </Tile>
              </View>
            </View>
          ) : null}
        </View>
      )}
    </SafeAreaView>
  );
}

// The code, renewed by itself: a new one when it runs out (5 minutes) or is
// gone, and polled every few seconds (the server's interval) until someone
// enters it.
function CodePanel({ srv, onSignedIn }: { srv: string; onSignedIn: (r: SignedIn) => void }) {
  const [code, setCode] = useState<PairStartOut | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [round, setRound] = useState(0); // bumping it asks for a new code
  // The latest callback, read when the sign-in arrives: a new callback (the
  // accounts list loading) must not throw away the code on screen.
  const signedIn = useRef(onSignedIn);
  useEffect(() => { signedIn.current = onSignedIn; }, [onSignedIn]);

  useEffect(() => {
    const ctrl = new AbortController();
    let timer: ReturnType<typeof setTimeout> | null = null;
    const later = (ms: number, fn: () => void) => { timer = setTimeout(fn, ms); };
    (async () => {
      let got: PairStartOut;
      try {
        got = await startTVCode(srv, ctrl.signal);
      } catch (e) {
        if (ctrl.signal.aborted) return;
        setCode(null);
        setError(e instanceof Error ? e.message : "No code just now");
        later(RETRY_MS, () => setRound((n) => n + 1));
        return;
      }
      if (ctrl.signal.aborted) return;
      setError(null);
      setCode(got);
      const until = Date.now() + got.expires_in * 1000;
      const poll = async () => {
        if (ctrl.signal.aborted) return;
        if (Date.now() >= until) { setRound((n) => n + 1); return; }
        try {
          const res = await pollTVCode(srv, got.poll, ctrl.signal);
          if (ctrl.signal.aborted) return;
          if (res) { signedIn.current(res); return; }
        } catch (e) {
          if (ctrl.signal.aborted) return;
          // Gone (used, or ran out early): a new code at once. Anything
          // else (no connection) keeps this code and asks again.
          if (e instanceof ApiError && e.status === 410) { setRound((n) => n + 1); return; }
        }
        later(got.interval * 1000, poll);
      };
      later(got.interval * 1000, poll);
    })();
    return () => { ctrl.abort(); if (timer) clearTimeout(timer); };
  }, [srv, round]);

  const qr = code ? qrPath(linkUrl(srv, code.code)) : null;
  return (
    <View style={st.left}>
      <Text style={st.h2}>Sign in with a code</Text>
      <Text testID="tv-code" style={st.code} accessibilityLabel={code ? code.code.split("").join(" ") : "Loading"}>{code ? code.code : "····-····"}</Text>
      {error ? <Text style={st.err}>{error}</Text> : null}
      <View style={st.qrRow}>
        <View style={st.qr}>
          {qr ? (
            <Svg width={150} height={150} viewBox={`0 0 ${qr.size} ${qr.size}`}>
              <Rect width={qr.size} height={qr.size} fill="#fff" />
              <Path d={qr.d} fill="#000" />
            </Svg>
          ) : <ActivityIndicator color={colors.accent} />}
        </View>
        <Text style={st.linkText}>{shortHost(srv)}/link</Text>
      </View>
    </View>
  );
}

// A text box that shows the remote's focus (a TextInput draws none of its own).
function Field(props: TextInputProps & { inputRef?: React.Ref<TextInput> }) {
  const [focused, setFocused] = useState(false);
  const { inputRef, style, ...rest } = props;
  return (
    <TextInput {...caret} {...rest} ref={inputRef}
      onFocus={(e) => { setFocused(true); rest.onFocus?.(e); }}
      onBlur={(e) => { setFocused(false); rest.onBlur?.(e); }}
      placeholderTextColor={colors.text3}
      style={[st.input, focused && { borderColor: colors.accent }, style]} />
  );
}

function AddressStep({ initial, failed, onDone, onCancel }: {
  initial: string; failed: boolean; onDone: (srv: string) => void; onCancel?: () => void;
}) {
  const [value, setValue] = useState(initial.replace(/^https:\/\//, ""));
  const go = () => { const n = normalizeServer(value); if (n) onDone(n); };
  return (
    <View style={st.form}>
      <Text style={st.label}>Movie Night address</Text>
      <Field value={value} onChangeText={setValue} autoCapitalize="none" autoCorrect={false} keyboardType="url"
        returnKeyType="go" submitBehavior="blurAndSubmit" onSubmitEditing={go} placeholder="movienight.example.com"
        hasTVPreferredFocus testID="tv-address" />
      {failed ? <Text style={st.err}>No Movie Night answered at this address.</Text> : null}
      <View style={st.formButtons}>
        <Button kind="request" label="Continue" onPress={go} style={{ flex: 1 }} />
        {onCancel ? <Button label="Cancel" onPress={onCancel} style={{ flex: 1 }} /> : null}
      </View>
    </View>
  );
}

function PasswordStep({ srv, account, onDone, onBack }: {
  srv: string; account: KnownAccount | null; onDone: (r: SignedIn) => void; onBack: () => void;
}) {
  const [username, setUsername] = useState(account?.username ?? "");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const passwordRef = useRef<TextInput>(null);
  const go = async () => {
    if (busy) return;
    if (!username.trim() || !password) { setError(!username.trim() ? "Type your username." : "Type your password."); return; }
    setBusy(true);
    setError(null);
    try {
      onDone(await signInWithPassword(srv, username, password));
    } catch (e) {
      setError((e instanceof Error && e.message) || "Sign-in failed");
      setBusy(false);
    }
  };
  return (
    <View style={st.form}>
      {account ? (
        <View style={st.who}>
          <Avatar name={account.name} avatar={account.avatar} colour={account.colour} size={56} />
          <Text style={st.whoName}>{account.name}</Text>
        </View>
      ) : (
        <>
          <Text style={st.label}>Username</Text>
          <Field value={username} onChangeText={(v) => { setUsername(v); setError(null); }} autoCapitalize="none" autoCorrect={false}
            autoComplete="username" returnKeyType="next" submitBehavior="submit"
            onSubmitEditing={() => passwordRef.current?.focus()} hasTVPreferredFocus testID="tv-username" />
        </>
      )}
      <Text style={[st.label, !account && { marginTop: 10 }]}>Password</Text>
      <Field inputRef={passwordRef} value={password} onChangeText={(v) => { setPassword(v); setError(null); }} secureTextEntry
        autoCapitalize="none" autoCorrect={false} autoComplete="current-password" returnKeyType="done"
        submitBehavior="blurAndSubmit" onSubmitEditing={go} hasTVPreferredFocus={!!account} testID="tv-password" />
      {error ? <Text style={st.err} accessibilityRole="alert">{error}</Text> : null}
      <View style={st.formButtons}>
        <Button kind="request" label="Sign in" busy={busy} onPress={go} style={{ flex: 1 }} testID="tv-signin" />
        <Button label="Back" onPress={onBack} style={{ flex: 1 }} />
      </View>
    </View>
  );
}

function Tile({ label, children, onPress, onLongPress, preferred, testID }: {
  label: string; children: React.ReactNode; onPress: () => void; onLongPress?: () => void; preferred?: boolean; testID?: string;
}) {
  return (
    <Pressable onPress={onPress} onLongPress={onLongPress} hasTVPreferredFocus={preferred} testID={testID}
      accessibilityRole="button" accessibilityLabel={label} style={st.tile}>
      {({ focused }) => (
        <>
          <View style={[st.tileRing, focused && st.tileRingOn]}>{children}</View>
          <Text style={[st.tileName, focused && { color: colors.text }]} numberOfLines={1}>{label}</Text>
        </>
      )}
    </Pressable>
  );
}

// Sizes in points: a 1080p TV is 960 by 540.
const st = StyleSheet.create({
  screen: { flex: 1, backgroundColor: colors.bg, paddingHorizontal: 48, paddingTop: 24 },
  top: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", marginBottom: 18 },
  brand: { color: colors.text, fontSize: 26, fontWeight: "800" },
  host: { flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 14, height: 40, borderRadius: 20, borderWidth: 2, borderColor: "transparent" },
  hostText: { color: colors.text3, fontSize: 16 },
  why: { color: "#f3d79a", fontSize: 15, marginBottom: 12 },
  cols: { flex: 1, flexDirection: "row", gap: 48 },
  left: { flex: 1, backgroundColor: colors.surface, borderRadius: 22, borderWidth: 1, borderColor: colors.line, padding: 26, alignSelf: "flex-start" },
  right: { flex: 1 },
  h2: { color: colors.text2, fontSize: 18, fontWeight: "700", marginBottom: 10 },
  code: { color: colors.accent, fontSize: 52, fontWeight: "800", letterSpacing: 6, fontVariant: ["tabular-nums"] },
  qrRow: { flexDirection: "row", alignItems: "center", gap: 20, marginTop: 18 },
  qr: { width: 150, height: 150, borderRadius: 10, overflow: "hidden", backgroundColor: "#fff", alignItems: "center", justifyContent: "center" },
  linkText: { color: colors.text3, fontSize: 16, flexShrink: 1 },
  tiles: { flexDirection: "row", flexWrap: "wrap", gap: 22 },
  tile: { width: 112, alignItems: "center" },
  tileRing: { borderRadius: 26, borderWidth: 3, borderColor: "transparent", padding: 3 },
  tileRingOn: { borderColor: colors.accent, transform: [{ scale: 1.06 }] },
  plainTile: { width: 92, height: 92, borderRadius: 20, backgroundColor: colors.surface2, alignItems: "center", justifyContent: "center" },
  tileName: { color: colors.text2, fontSize: 16, fontWeight: "700", marginTop: 6, maxWidth: 112 },
  // The form keeps to the top half: the keyboard takes the bottom one.
  form: { width: 520, alignSelf: "center" },
  label: { color: colors.text2, fontSize: 15, fontWeight: "700", marginBottom: 6 },
  input: { height: 50, borderRadius: 12, backgroundColor: colors.surface, borderWidth: 2, borderColor: colors.line2, color: colors.text, paddingHorizontal: 14, fontSize: 18 },
  formButtons: { flexDirection: "row", gap: 14, marginTop: 16 },
  who: { flexDirection: "row", alignItems: "center", gap: 14, marginBottom: 14 },
  whoName: { color: colors.text, fontSize: 22, fontWeight: "800" },
  err: { color: "#ffc2c2", fontSize: 15, marginTop: 10 },
});
