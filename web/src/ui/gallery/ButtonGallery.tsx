import { Plus, Star, Upload, X } from "lucide-react";
import { useState } from "react";
import { Button, ButtonGroup, IconButton, Spinner } from "../button";
import type { ButtonVariant } from "../button";
import { GallerySection, Specimen } from "./GallerySection";

const variants: ButtonVariant[] = ["ink", "outline", "ghost", "danger", "link"];
const sizes = ["sm", "md", "lg"] as const;

/** Gallery section for the button family: every variant and state. */
export function ButtonGallery() {
  const [pressed, setPressed] = useState(false);
  return (
    <GallerySection title="Buttons">
      {sizes.map((size) => (
        <Specimen key={size} label={`Button, size ${size}`}>
          {variants.map((variant) => (
            <Button key={variant} variant={variant} size={size}>
              {variant}
            </Button>
          ))}
        </Specimen>
      ))}
      <Specimen label="Button with icons">
        <Button leadingIcon={<Upload />}>Upload</Button>
        <Button trailingIcon={<Plus />}>New album</Button>
        <Button variant="ink" leadingIcon={<Upload />} trailingIcon={<Plus />}>
          Both
        </Button>
      </Specimen>
      <Specimen label="Button pending">
        {variants.map((variant) => (
          <Button key={variant} variant={variant} pending>
            Saving
          </Button>
        ))}
      </Specimen>
      <Specimen label="Button disabled">
        {variants.map((variant) => (
          <Button key={variant} variant={variant} disabled>
            {variant}
          </Button>
        ))}
      </Specimen>
      <div className="flex flex-col gap-2">
        <span className="text-label text-fg-subtle">Button full width</span>
        <Button fullWidth variant="ink">
          Continue
        </Button>
      </div>
      <Specimen label="Button rendered as a link">
        <Button render={<a href="#buttons" />}>Open albums</Button>
        <Button variant="link" render={<a href="#buttons" />}>
          Read more
        </Button>
      </Specimen>
      {sizes.map((size) => (
        <Specimen key={size} label={`IconButton, size ${size}`}>
          {(["ghost", "outline", "ink", "danger"] as const).map((variant) => (
            <IconButton
              key={variant}
              label={variant}
              icon={<X />}
              variant={variant}
              size={size}
              tooltip={false}
            />
          ))}
        </Specimen>
      ))}
      <Specimen label="IconButton pressed, pending, disabled">
        <IconButton
          label="Favourite"
          icon={<Star />}
          pressed={pressed}
          onClick={() => setPressed(!pressed)}
        />
        <IconButton label="Pressed" icon={<Star />} pressed />
        <IconButton label="Pending" icon={<Star />} pending />
        <IconButton label="Disabled" icon={<Star />} disabled />
      </Specimen>
      <div className="flex flex-col gap-2">
        <span className="text-label text-fg-subtle">IconButton on media</span>
        <div className="flex items-center gap-3 rounded-lg bg-media-black p-4">
          <IconButton label="Close" icon={<X />} onMedia />
          <IconButton label="Favourite" icon={<Star />} onMedia pressed />
          <IconButton label="Pending" icon={<Star />} onMedia pending />
        </div>
      </div>
      <Specimen label="ButtonGroup">
        <ButtonGroup>
          <Button>Day</Button>
          <Button>Week</Button>
          <Button>Month</Button>
        </ButtonGroup>
      </Specimen>
      <Specimen label="Spinner sizes">
        {([12, 16, 20, 24] as const).map((size) => (
          <Spinner key={size} size={size} />
        ))}
      </Specimen>
    </GallerySection>
  );
}
