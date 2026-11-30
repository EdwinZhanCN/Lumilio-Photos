import { Dialog } from "@lumilio/ui";
import PhotoPicker from "@/features/assets/picker";
import { useI18n } from "@/lib/i18n.tsx";

interface AvatarPickerDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  scopeId: string;
  onSelect: (assetId: string) => void;
}

/** Choose one photograph as a person's avatar. */
export function AvatarPickerDialog({
  open,
  onOpenChange,
  scopeId,
  onSelect,
}: AvatarPickerDialogProps) {
  const { t } = useI18n();
  const title = t("settings.account.avatarPhoto", "Avatar photo");
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={title} size="lg" hideCancel>
      <div className="h-[60dvh] min-h-0 overflow-hidden rounded-lg border border-border">
        <PhotoPicker scopeId={scopeId} onSelect={onSelect} title={title} />
      </div>
    </Dialog>
  );
}
