// Android TV: the same app, built with EXPO_TV=1 (README, "Android TV").
// Platform.isTV is true there and false on every phone, so a phone never
// takes a TV branch.
import { Platform, type ViewStyle } from "react-native";

import { colors } from "./theme";

export const isTV = Platform.isTV;

/** The focus ring a remote's D-pad moves around. Drawn only when focused,
 * which a touch screen never is. */
export const focusRing: ViewStyle = { borderColor: colors.accent, borderWidth: 2 };
