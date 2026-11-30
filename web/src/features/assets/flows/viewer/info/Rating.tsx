import { Star, X } from "lucide-react";
import { IconButton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

interface RatingProps {
  /** 0 to 5; 0 is unrated. Optimistic or stored: the parent decides. */
  rating: number;
  onRatingChange: (rating: number) => void;
  disabled?: boolean;
}

/** Five stars and a way back to unrated. Neutral: a rating is a fact, not a selection. */
export function Rating({ rating, onRatingChange, disabled = false }: RatingProps) {
  const { t } = useI18n();
  return (
    <div className="-ml-1.5 flex items-center">
      {[1, 2, 3, 4, 5].map((star) => (
        <IconButton
          key={star}
          size="sm"
          tooltip={false}
          disabled={disabled}
          pressed={star <= rating}
          label={t("rating.stars", { count: star })}
          icon={<Star className={star <= rating ? "fill-current" : undefined} />}
          className="aria-pressed:text-fg"
          onClick={() => onRatingChange(star)}
        />
      ))}
      <IconButton
        size="sm"
        tooltip={false}
        disabled={disabled || rating === 0}
        label={t("rating.unrated")}
        icon={<X />}
        onClick={() => onRatingChange(0)}
      />
    </div>
  );
}
