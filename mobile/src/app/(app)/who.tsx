// "Who's watching?" (components/WhoIsWatching). Shown by the (app) layout
// whenever lib/profiles says so; there is no link to it.
import { WhoIsWatching } from "@/components/WhoIsWatching";
import { useProfileGate } from "@/lib/profiles";

export default function Who() {
  const gate = useProfileGate();
  return <WhoIsWatching closable={gate.closable} />;
}
