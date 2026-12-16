import { Slider } from "nsh/base";
import { Image, ShaderEffect, signal, Text, UrlScheme, View } from "nsh";
import { DEVELOP_WGSL } from "./develop-wgsl";

// S9 (loaded with import()): the frozen develop shader as a ShaderEffect over a 640×480 photo.
// ?p=<json> sets the 13 parameters; the slider drives exposure live.
const names = ["exposure", "contrast", "highlights", "shadows", "whites", "blacks", "temperature", "tint", "vibrance", "saturation", "clarity", "sharpness", "noise_reduction"] as const;
// ?trivial=1: one sample and an exposure multiply, to separate shader cost.
const TRIVIAL = "struct Uniforms { exposure: f32, contrast: f32, highlights: f32, shadows: f32, whites: f32, blacks: f32, temperature: f32, tint: f32, vibrance: f32, saturation: f32, clarity: f32, sharpness: f32, noise_reduction: f32, }\nfn shade(uv: vec2f) -> vec4f { let c = sample_content(uv); return vec4f(c.rgb * pow(2.0, uniforms.exposure), c.a); }\n";
const trivial = new URL(UrlScheme.url() ?? "http://localhost/").searchParams.get("trivial") === "1";
const preset = JSON.parse(new URL(UrlScheme.url() ?? "http://localhost/").searchParams.get("p") ?? "{}") as Record<string, number>;

export function Develop() {
  const params = signal<Record<string, number>>(Object.fromEntries(names.map((n) => [n, preset[n] ?? 0])));
  const changes = signal(0);
  return (
    <View style={{ width: 1000, height: 640, backgroundColor: "#000" }}>
      <Text style={{ color: "#fff" }}>{`Studio exposure=${params().exposure.toFixed(2)} changes=${changes()}`}</Text>
      <ShaderEffect testID="preview" source={trivial ? TRIVIAL : DEVELOP_WGSL} uniforms={params()} style={{ width: 640, height: 480 }}>
        <Image src="/img/photo.png" style={{ width: 640, height: 480 }} />
      </ShaderEffect>
      <View style={{ width: 600, padding: 16 }}>
        <Slider
          accessibilityLabel="Exposure"
          testID="exposure"
          style={{ height: 24 }}
          trackClass="h-1 rounded-full bg-muted"
          rangeClass="bg-primary"
          thumbClass="size-4 rounded-full bg-white"
          min={-2}
          max={2}
          step={0.01}
          value={params().exposure}
          onChange={({ value }) => {
            params.set({ ...params(), exposure: Number(value) });
            changes.set(changes() + 1);
          }}
        />
      </View>
    </View>
  );
}

/** Mounted hidden after the first screen to load the shader and slider parts. */
export function Warm() {
  return (
    <View style={{ position: "absolute", left: -4000, top: 0, width: 32, height: 32, opacity: 0 }}>
      <ShaderEffect source={TRIVIAL} uniforms={{ exposure: 0 }} style={{ width: 32, height: 32 }}>
        <View style={{ width: 32, height: 32 }} />
      </ShaderEffect>
      <Slider accessibilityLabel="Warm" style={{ height: 8 }} />
    </View>
  );
}
