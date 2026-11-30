import { useState } from "react";
import { Icon, iconHostProps, iconNames, playIconGesture, type IconName } from "../icon";
import { GallerySection, Specimen } from "./GallerySection";

const navigation: IconName[] = [
  "assets",
  "events",
  "people",
  "places",
  "albums",
  "folders",
  "tags",
  "favourites",
  "music",
  "utilities",
  "trash",
  "settings",
];

/** Gallery section for the icon family: the whole set, at both sizes and colours, and the motion. */
export function IconGallery() {
  const [active, setActive] = useState<IconName>("assets");
  return (
    <GallerySection title="Icons">
      <Specimen label="Tier one at 16 and 32, text-fg-muted">
        <div className="grid w-full grid-cols-[repeat(auto-fill,minmax(7rem,1fr))] gap-3 text-fg-muted">
          {iconNames.map((name) => (
            <div key={name} className="flex flex-col gap-2 bg-bg-sunken p-3">
              <div className="flex items-end gap-3">
                <Icon name={name} size={16} />
                <Icon name={name} size={32} />
              </div>
              <span className="text-caption text-fg-subtle">{name}</span>
            </div>
          ))}
        </div>
      </Specimen>
      <Specimen label="Where you are, text-accent-text">
        <div className="grid w-full grid-cols-[repeat(auto-fill,minmax(7rem,1fr))] gap-3 text-accent-text">
          {iconNames.map((name) => (
            <div key={name} className="flex items-end gap-3 bg-bg-sunken p-3">
              <Icon name={name} size={16} />
              <Icon name={name} size={32} />
            </div>
          ))}
        </div>
      </Specimen>
      <Specimen label="Navigation rows: rest the pointer on one (a tap plays the gesture)">
        <div className="flex w-56 flex-col gap-px rounded-lg border border-border bg-bg-sunken p-2">
          {navigation.map((name) => {
            const selected = name === active;
            return (
              <button
                key={name}
                type="button"
                {...iconHostProps}
                aria-pressed={selected}
                onClick={(event) => {
                  setActive(name);
                  playIconGesture(event.currentTarget);
                }}
                className={
                  selected
                    ? "flex h-8 items-center gap-3 rounded-md bg-accent-soft px-2 text-body font-medium text-fg"
                    : "flex h-8 items-center gap-3 rounded-md px-2 text-body text-fg-muted hover:bg-hover"
                }
              >
                <Icon name={name} className={selected ? "text-accent-text" : undefined} />
                {name}
              </button>
            );
          })}
        </div>
      </Specimen>
    </GallerySection>
  );
}
