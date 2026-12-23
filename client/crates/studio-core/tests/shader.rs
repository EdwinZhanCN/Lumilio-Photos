//! `develop` against the preview's shader: `develop.wgsl` itself runs on this
//! machine's GPU (Metal, Vulkan or Direct3D 12; Mesa's lavapipe where there is
//! none, as in CI) over the same photo, and every channel has to agree.
use std::fmt::Write;
use studio_core::{Adjustments, develop};
use wgpu::util::{BufferInitDescriptor, DeviceExt};

const SHADER: &str = include_str!("../../../src/features/studio/develop.wgsl");
const WIDTH: usize = 96;
const HEIGHT: usize = 64;

/// What nsh's ShaderEffect gives `shade`: its uniforms, the content's size and
/// the content, sampled at pixel centres here.
const HOST: &str = "
struct Nsh { size: vec2f, scale: f32 }
@group(0) @binding(0) var<storage, read> uniforms: Uniforms;
@group(0) @binding(1) var<storage, read> photo: array<u32>;
@group(0) @binding(2) var<storage, read_write> developed: array<u32>;
const nsh = Nsh(vec2f(WIDTH, HEIGHT), 1.0);
fn sample_content(uv: vec2f) -> vec4f {
  let at = clamp(vec2i(floor(uv * nsh.size)), vec2i(0), vec2i(nsh.size) - 1);
  return unpack4x8unorm(photo[at.y * i32(nsh.size.x) + at.x]);
}
@compute @workgroup_size(1) fn main(@builtin(global_invocation_id) id: vec3u) {
  let uv = (vec2f(id.xy) + 0.5) / nsh.size;
  developed[id.y * u32(nsh.size.x) + id.x] = pack4x8unorm(shade(uv));
}
";

struct Gpu {
    device: wgpu::Device,
    queue: wgpu::Queue,
    pipeline: wgpu::ComputePipeline,
}

impl Gpu {
    fn new() -> Self {
        let instance = wgpu::Instance::new(wgpu::InstanceDescriptor::new_without_display_handle());
        let adapter = pollster::block_on(instance.request_adapter(&wgpu::RequestAdapterOptions::default())).expect("a GPU adapter (on Linux without one: mesa-vulkan-drivers)");
        let (device, queue) = pollster::block_on(adapter.request_device(&wgpu::DeviceDescriptor::default())).unwrap();
        let host = HOST.replace("WIDTH", &WIDTH.to_string()).replace("HEIGHT", &HEIGHT.to_string());
        let module = device.create_shader_module(wgpu::ShaderModuleDescriptor { label: None, source: wgpu::ShaderSource::Wgsl(format!("{SHADER}{host}").into()) });
        let pipeline = device.create_compute_pipeline(&wgpu::ComputePipelineDescriptor { label: None, layout: None, module: &module, entry_point: None, compilation_options: Default::default(), cache: None });
        Self { device, queue, pipeline }
    }

    fn develop(&self, rgba: &[u8], a: &Adjustments) -> Vec<u8> {
        // In the order of the shader's struct.
        let uniforms = [
            a.exposure, a.contrast, a.highlights, a.shadows, a.whites, a.blacks, a.temperature, a.tint, a.vibrance, a.saturation, a.clarity, a.sharpness, a.noise_reduction,
        ];
        let uniforms: Vec<u8> = uniforms.iter().flat_map(|v| v.to_le_bytes()).collect();
        let input = |contents| self.device.create_buffer_init(&BufferInitDescriptor { label: None, contents, usage: wgpu::BufferUsages::STORAGE });
        let output = |usage| self.device.create_buffer(&wgpu::BufferDescriptor { label: None, size: rgba.len() as u64, usage, mapped_at_creation: false });
        let developed = output(wgpu::BufferUsages::STORAGE | wgpu::BufferUsages::COPY_SRC);
        let read = output(wgpu::BufferUsages::MAP_READ | wgpu::BufferUsages::COPY_DST);
        let buffers = [&input(&uniforms), &input(rgba), &developed];
        let entries: Vec<_> = buffers.iter().zip(0..).map(|(buffer, binding)| wgpu::BindGroupEntry { binding, resource: buffer.as_entire_binding() }).collect();
        let group = self.device.create_bind_group(&wgpu::BindGroupDescriptor { label: None, layout: &self.pipeline.get_bind_group_layout(0), entries: &entries });
        let mut encoder = self.device.create_command_encoder(&Default::default());
        {
            let mut pass = encoder.begin_compute_pass(&Default::default());
            pass.set_pipeline(&self.pipeline);
            pass.set_bind_group(0, &group, &[]);
            pass.dispatch_workgroups(WIDTH as u32, HEIGHT as u32, 1);
        }
        encoder.copy_buffer_to_buffer(&developed, 0, &read, 0, rgba.len() as u64);
        self.queue.submit([encoder.finish()]);
        read.map_async(wgpu::MapMode::Read, .., |result| result.unwrap());
        self.device.poll(wgpu::PollType::wait_indefinitely()).unwrap();
        read.get_mapped_range(..).unwrap().to_vec()
    }
}

/// Every hue from black to white in smooth ramps, then hard edges and noise,
/// where the blur, the halo mask and the clamps matter.
fn photo() -> Vec<u8> {
    let mut noise = 1u32;
    let mut rgba = Vec::with_capacity(WIDTH * HEIGHT * 4);
    for y in 0..HEIGHT {
        for x in 0..WIDTH {
            let level = |phase: usize| {
                let hue = ((x * 6 / 48 + phase) % 6) as f32 / 5.0;
                (y as f32 / (HEIGHT - 1) as f32 * 255.0 * (0.3 + 0.7 * hue)) as u8
            };
            let color = if x < 48 {
                [level(0), level(2), level(4)]
            } else if x < 72 {
                [if (x / 6 + y / 8).is_multiple_of(2) { 250 } else { 6 }; 3]
            } else {
                noise = noise.wrapping_mul(1_664_525).wrapping_add(1_013_904_223);
                [24, 16, 8].map(|shift| (noise >> shift) as u8)
            };
            rgba.extend(color);
            rgba.push(255);
        }
    }
    rgba
}

fn cases() -> Vec<Adjustments> {
    let zero = Adjustments::default();
    let mut cases = vec![zero];
    for v in [-3.0, -0.5, 0.5, 3.0] {
        cases.push(Adjustments { exposure: v, ..zero });
    }
    for v in [-100.0, -35.0, 35.0, 100.0] {
        cases.extend([
            Adjustments { contrast: v, ..zero },
            Adjustments { highlights: v, ..zero },
            Adjustments { shadows: v, ..zero },
            Adjustments { whites: v, ..zero },
            Adjustments { blacks: v, ..zero },
            Adjustments { temperature: v, ..zero },
            Adjustments { tint: v, ..zero },
            Adjustments { vibrance: v, ..zero },
            Adjustments { saturation: v, ..zero },
            Adjustments { clarity: v, ..zero },
        ]);
    }
    for v in [35.0, 100.0] {
        cases.extend([Adjustments { sharpness: v, ..zero }, Adjustments { noise_reduction: v, ..zero }]);
    }
    // Together, so the order of the steps counts.
    let edit = Adjustments {
        exposure: 0.8,
        contrast: 25.0,
        highlights: -60.0,
        shadows: 45.0,
        whites: 15.0,
        blacks: -20.0,
        temperature: 18.0,
        tint: -8.0,
        vibrance: 30.0,
        saturation: -12.0,
        clarity: 40.0,
        sharpness: 35.0,
        noise_reduction: 20.0,
    };
    cases.extend([edit, Adjustments { exposure: -1.5, highlights: 80.0, whites: -70.0, blacks: 60.0, vibrance: -50.0, ..edit }]);
    cases
}

#[test]
fn develops_as_the_preview_shader_does() {
    let gpu = Gpu::new();
    let photo = photo();
    let mut failures = String::new();
    for case in cases() {
        let shader = gpu.develop(&photo, &case);
        let ours = develop(&photo, WIDTH, &case);
        // One level: the two round their powers and logarithms differently.
        let (at, worst) = shader.iter().zip(&ours).map(|(a, b)| a.abs_diff(*b)).enumerate().max_by_key(|(_, d)| *d).unwrap();
        if worst > 1 {
            writeln!(failures, "{worst} levels at pixel {} channel {}: shader {}, CPU {} for {case:?}", at / 4, at % 4, shader[at], ours[at]).unwrap();
        }
    }
    assert!(failures.is_empty(), "\n{failures}");
}

#[test]
fn a_neutral_develop_keeps_the_photo_and_alpha_is_always_kept() {
    let mut photo = photo();
    assert_eq!(develop(&photo, WIDTH, &Adjustments::default()), photo);
    photo.iter_mut().skip(3).step_by(4).enumerate().for_each(|(i, alpha)| *alpha = i as u8);
    let developed = develop(&photo, WIDTH, &Adjustments { exposure: 1.0, ..Default::default() });
    assert!(developed.iter().skip(3).step_by(4).eq(photo.iter().skip(3).step_by(4)));
}
