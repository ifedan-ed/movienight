// The App Store screenshots' way in: movienight://e2e-signin?token=<token>
// signs the test build in as the screenshot user, with a device token minted
// for the run (scripts/test-session.sh). With &server=<address> it signs in
// to that server instead: the made-up catalogue the store screenshots show
// (https://movienight.example.com/store-demo, .maestro/shared/signin-demo.yaml).
// It works only in builds made with
// EXPO_PUBLIC_E2E=1 (eas.json's e2e profile); in every other build the value
// is inlined as undefined, this page only goes home, and the sign-in code is
// dropped.
import { useEffect } from "react";
import { router, useLocalSearchParams } from "expo-router";

import { useSession } from "@/lib/session";

const E2E = process.env.EXPO_PUBLIC_E2E === "1";

export default function E2ESignIn() {
  const { token, server: other } = useLocalSearchParams<{ token?: string; server?: string }>();
  const { server, setSignedIn } = useSession();
  useEffect(() => {
    if (E2E && token) setSignedIn(other || server, token, null).then(() => router.replace("/"));
    else router.replace("/");
  }, [token, other, server, setSignedIn]);
  return null;
}
