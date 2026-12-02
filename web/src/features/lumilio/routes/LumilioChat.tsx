import { useEffect } from "react";
import { Navigate } from "react-router-dom";
import { openAgentPanel } from "../state/panelStore";

/** `/lumilio` has no page of its own: it opens the agent panel maximised
 * on its Pins tab, over the home page. */
export default function LumilioChat() {
  useEffect(() => {
    openAgentPanel({ tab: "pins", maximised: true });
  }, []);
  return <Navigate to="/" replace />;
}
