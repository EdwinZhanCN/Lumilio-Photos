import {
  CircleAlert,
  Download,
  Lock,
  Pause,
  ScanSearch,
  TriangleAlert,
  Unplug,
  Wrench,
} from "lucide-react";
import type { ReactNode } from "react";
import { Badge, type BadgeProps } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { storageStateLabel } from "./storageStateCopy";
import type { RepositoryState } from "./storageViewModel";

type StateLook = { tone: NonNullable<BadgeProps["tone"]>; icon: ReactNode };

/**
 * One look per state. Only a warning or a failure takes a colour, and work in
 * progress takes the accent; everything else is neutral text. A healthy
 * Repository has no badge at all, so `available` is absent on purpose.
 */
const LOOKS: Record<Exclude<RepositoryState, "available">, StateLook> = {
  scanning: { tone: "accent", icon: <ScanSearch aria-hidden /> },
  importing: { tone: "accent", icon: <Download aria-hidden /> },
  maintenance: { tone: "neutral", icon: <Wrench aria-hidden /> },
  paused: { tone: "neutral", icon: <Pause aria-hidden /> },
  low_space: { tone: "warning", icon: <TriangleAlert aria-hidden /> },
  read_only: { tone: "warning", icon: <Lock aria-hidden /> },
  offline: { tone: "warning", icon: <Unplug aria-hidden /> },
  recovery_required: { tone: "warning", icon: <TriangleAlert aria-hidden /> },
  identity_error: { tone: "danger", icon: <CircleAlert aria-hidden /> },
};

/** The state word with its icon, or nothing while the Repository is plainly available. */
export default function RepositoryStateBadge({ state }: { state: RepositoryState }) {
  const { t } = useI18n();
  if (state === "available") return null;
  const look = LOOKS[state];
  return (
    <Badge tone={look.tone} variant="plain" icon={look.icon}>
      {storageStateLabel(t, state)}
    </Badge>
  );
}
