struct Uniforms {
  exposure: f32, contrast: f32, highlights: f32, shadows: f32, whites: f32, blacks: f32,
  temperature: f32, tint: f32, vibrance: f32, saturation: f32, clarity: f32, sharpness: f32,
  noise_reduction: f32,
}

const LUMA_COEFF = vec3<f32>(0.2126, 0.7152, 0.0722);

fn get_luma(c: vec3<f32>) -> f32 {
  return dot(c, LUMA_COEFF);
}

fn srgb_to_linear(c: vec3<f32>) -> vec3<f32> {
  let cutoff = vec3<f32>(0.04045);
  let a = vec3<f32>(0.055);
  let higher = pow((c + a) / (1.0 + a), vec3<f32>(2.4));
  let lower = c / 12.92;
  return select(higher, lower, c <= cutoff);
}

fn linear_to_srgb(c: vec3<f32>) -> vec3<f32> {
  let c_clamped = clamp(c, vec3<f32>(0.0), vec3<f32>(1.0));
  let cutoff = vec3<f32>(0.0031308);
  let a = vec3<f32>(0.055);
  let higher = (1.0 + a) * pow(c_clamped, vec3<f32>(1.0 / 2.4)) - a;
  let lower = c_clamped * 12.92;
  return select(higher, lower, c_clamped <= cutoff);
}

fn get_shadow_mult(luma: f32, sh: f32, bl: f32) -> f32 {
  var mult = 1.0;
  let safe_luma = max(luma, 0.0001);

  if (bl != 0.0) {
    let limit = 0.05;
    if (safe_luma < limit) {
      let x = safe_luma / limit;
      let mask = (1.0 - x) * (1.0 - x);
      let factor = min(exp2(bl * 0.75), 3.9);
      mult *= mix(1.0, factor, mask);
    }
  }
  if (sh != 0.0) {
    let limit = 0.1;
    if (safe_luma < limit) {
      let x = safe_luma / limit;
      let mask = (1.0 - x) * (1.0 - x);
      let factor = min(exp2(sh * 1.5), 3.9);
      mult *= mix(1.0, factor, mask);
    }
  }
  return mult;
}

fn apply_tonal_adjustments(color: vec3<f32>, blurred_linear: vec3<f32>, con: f32, sh: f32, wh: f32, bl: f32) -> vec3<f32> {
  var rgb = color;
  var blurred = blurred_linear;

  if (wh != 0.0) {
    let white_level = 1.0 - wh * 0.25;
    let w_mult = 1.0 / max(white_level, 0.01);
    rgb *= w_mult;
    blurred *= w_mult;
  }

  let pixel_luma = get_luma(max(rgb, vec3<f32>(0.0)));
  let blurred_luma = get_luma(max(blurred, vec3<f32>(0.0)));
  let edge_diff = abs(pow(max(pixel_luma, 0.0001), 0.5) - pow(max(blurred_luma, 0.0001), 0.5));
  let halo_protection = smoothstep(0.05, 0.25, edge_diff);

  if (sh != 0.0 || bl != 0.0) {
    let spatial_mult = get_shadow_mult(max(blurred_luma, 0.0001), sh, bl);
    let pixel_mult = get_shadow_mult(max(pixel_luma, 0.0001), sh, bl);
    rgb *= mix(spatial_mult, pixel_mult, halo_protection);
  }

  if (con != 0.0) {
    let safe_rgb = max(rgb, vec3<f32>(0.0));
    let g = 2.2;
    let perceptual = pow(safe_rgb, vec3<f32>(1.0 / g));
    let clamped_perceptual = clamp(perceptual, vec3<f32>(0.0), vec3<f32>(1.0));
    let strength = pow(2.0, con * 1.25);
    let high_part = 1.0 - 0.5 * pow(2.0 * (1.0 - clamped_perceptual), vec3<f32>(strength));
    let low_part = 0.5 * pow(2.0 * clamped_perceptual, vec3<f32>(strength));
    let curved_perceptual = select(high_part, low_part, clamped_perceptual < vec3<f32>(0.5));
    let contrast_adjusted_rgb = pow(curved_perceptual, vec3<f32>(g));
    let mix_factor = smoothstep(vec3<f32>(1.0), vec3<f32>(1.01), safe_rgb);
    rgb = mix(contrast_adjusted_rgb, rgb, mix_factor);
  }
  return rgb;
}

fn apply_highlights_adjustment(color_in: vec3<f32>, highlights_adj: f32) -> vec3<f32> {
  if (highlights_adj == 0.0) { return color_in; }

  let pixel_luma = get_luma(max(color_in, vec3<f32>(0.0)));
  let highlight_mask = smoothstep(0.3, 0.95, tanh(max(pixel_luma, 0.0001) * 1.5));
  if (highlight_mask < 0.001) { return color_in; }

  var final_adjusted_color: vec3<f32>;
  if (highlights_adj < 0.0) {
    var new_luma: f32;
    if (pixel_luma <= 1.0) {
      let gamma = 1.0 - highlights_adj * 1.75;
      new_luma = pow(pixel_luma, gamma);
    } else {
      let luma_excess = pixel_luma - 1.0;
      let compression_strength = -highlights_adj * 6.0;
      let compressed_excess = luma_excess / (1.0 + luma_excess * compression_strength);
      new_luma = 1.0 + compressed_excess;
    }
    let tonally_adjusted_color = color_in * (new_luma / max(pixel_luma, 0.0001));
    let desaturation_amount = smoothstep(1.0, 10.0, pixel_luma);
    final_adjusted_color = mix(tonally_adjusted_color, vec3<f32>(new_luma), desaturation_amount);
  } else {
    final_adjusted_color = color_in * pow(2.0, highlights_adj * 1.75);
  }

  return mix(color_in, final_adjusted_color, highlight_mask);
}

fn apply_creative_color(color: vec3<f32>, sat: f32, vib: f32) -> vec3<f32> {
  var processed = color;
  let luma = get_luma(processed);

  if (sat != 0.0) {
    processed = mix(vec3<f32>(luma), processed, 1.0 + sat);
  }
  if (vib == 0.0) { return processed; }

  let c_max = max(processed.r, max(processed.g, processed.b));
  let c_min = min(processed.r, min(processed.g, processed.b));
  let delta = c_max - c_min;
  if (delta < 0.02) { return processed; }

  let current_sat = delta / max(c_max, 0.001);
  var amount: f32;
  if (vib > 0.0) {
    let sat_mask = 1.0 - smoothstep(0.4, 0.9, current_sat);
    amount = vib * sat_mask * 3.0;
  } else {
    let desat_mask = 1.0 - smoothstep(0.2, 0.8, current_sat);
    amount = vib * desat_mask;
  }
  return mix(vec3<f32>(luma), processed, 1.0 + amount);
}

fn apply_white_balance(color: vec3<f32>, temp: f32, tnt: f32) -> vec3<f32> {
  let temp_kelvin_mult = vec3<f32>(1.0 + temp * 0.2, 1.0 + temp * 0.05, 1.0 - temp * 0.2);
  let tint_mult = vec3<f32>(1.0 + tnt * 0.25, 1.0 - tnt * 0.25, 1.0 + tnt * 0.25);
  return color * temp_kelvin_mult * tint_mult;
}


fn texel() -> vec2f { return 1.0 / (nsh.size * nsh.scale); }

fn sample_linear(uv: vec2f) -> vec3<f32> {
  return srgb_to_linear(sample_content(clamp(uv, vec2f(0.0), vec2f(1.0))).rgb);
}

fn shade(uv: vec2f) -> vec4f {
  let t = texel();
  var color = sample_linear(uv);
  var sum = vec3<f32>(0.0);
  for (var y = -1; y <= 1; y = y + 1) {
    for (var x = -1; x <= 1; x = x + 1) {
      sum += sample_linear(uv + vec2f(f32(x), f32(y)) * t);
    }
  }
  let blurred = sum / 9.0;
  let adjustments = uniforms;
  let noise_amount = clamp(adjustments.noise_reduction / 100.0, 0.0, 1.0) * 0.75;
  color = mix(color, blurred, noise_amount);
  let sharpness = max(adjustments.sharpness / 100.0, 0.0) * 0.65;
  color = max(color + (color - blurred) * sharpness, vec3<f32>(0.0));
  color *= pow(2.0, adjustments.exposure);
  color = apply_highlights_adjustment(color, adjustments.highlights / 100.0);
  color = apply_tonal_adjustments(color, blurred, adjustments.contrast / 100.0, adjustments.shadows / 100.0, adjustments.whites / 100.0, adjustments.blacks / 100.0);
  color = apply_white_balance(color, adjustments.temperature / 100.0, adjustments.tint / 100.0);
  color = apply_creative_color(color, adjustments.saturation / 100.0, adjustments.vibrance / 100.0);
  let clarity = adjustments.clarity / 100.0;
  if (clarity != 0.0) {
    let lum = get_luma(color);
    color = mix(vec3<f32>(lum), color, 1.0 + clarity * 0.18);
  }
  return vec4f(linear_to_srgb(color), sample_content(uv).a);
}
