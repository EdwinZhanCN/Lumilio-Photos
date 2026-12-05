<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { Check, Clipboard, Download, ServerCog } from '@lucide/vue'

// The Lumi image that deploy/compose pins, injected at build time.
declare const __LUMI_IMAGE__: string

type Placement = 'local' | 'remote'
type Backend = 'cpu' | 'cuda' | 'vulkan'
type Region = 'other' | 'cn'
type Service = 'siglip' | 'face' | 'ocr' | 'bioclip'
type CopyTarget = 'env' | 'override' | 'compose' | 'command'

const props = withDefaults(defineProps<{ lang?: 'zh-CN' | 'en' }>(), {
  lang: 'zh-CN',
})

const messages = {
  'zh-CN': {
    eyebrow: 'Lumi · Docker 向导',
    title: '为 Lumen Intelligence 部署一个 Lumi 节点',
    intro: 'Lumi 是 Lumilio Photos 的推理节点。同一个镜像支持 CPU、NVIDIA CUDA 和 Vulkan；向导只生成 LUMI_* 环境变量和需要时的 GPU 设备映射。',
    steps: ['运行位置', '计算硬件', '模型能力', '确认部署'],
    step: '步骤',
    placementTitle: 'Lumi 运行在哪里？',
    placementIntro: '两种方式可以同时使用：Lumilio Photos 会合并所有节点，并优先把任务交给 GPU 节点。',
    placements: {
      local: {
        title: '和 Lumilio Photos 同一台主机',
        badge: 'compose.yml',
        summary: '用 ml profile 启动 compose.yml 里的 lumi 服务。',
      },
      remote: {
        title: '局域网里的另一台机器',
        badge: 'lumi.compose.yml',
        summary: '例如一台带 GPU 的电脑或服务器，运行独立的 lumi.compose.yml。',
      },
    },
    macNote: 'macOS 上的 Docker 无法使用 Metal。在 Mac 上请改用 Lumilio Photos 桌面版，或用 lumi.lumilio.org 的安装脚本原生安装 Lumi。',
    hardwareTitle: 'Lumi 将使用哪种硬件？',
    hardwareIntro: '镜像只有一个；选择 GPU 时向导会加入对应的设备映射。',
    recommended: '不确定就选它',
    requirements: '主机要求',
    included: '向导会加入',
    toolkit: '安装 NVIDIA Container Toolkit',
    experimental: '实验性',
    servicesTitle: '选择需要的模型能力',
    servicesIntro: '默认开启图像语义分析、人物识别和 OCR文字识别。BioCLIP物种识别需要更多内存。',
    emptyServices: '至少选择一项模型能力后才能继续。',
    fixedModel: '固定模型',
    semanticModel: '语义模型',
    speciesCatalog: '物种目录',
    regionTitle: '模型下载源',
    regionOtherTitle: '全球（huggingface.co）',
    regionCnTitle: '中国大陆（hf-mirror.com）',
    reviewTitle: '确认后启动',
    summaryPlacement: '运行位置',
    summaryHardware: '计算硬件',
    summaryServices: '启用能力',
    summaryResources: '资源参考',
    resources: (disk: string, memory: string) => `模型约 ${disk} GB · 内存约 ${memory} GB`,
    localEnvTitle: '1. 把这些行加入 compose.yml 旁边的 .env',
    localOverrideTitle: '2. 在同一目录保存 compose.override.yml',
    localOverrideNote: 'docker compose 会自动合并 compose.override.yml，所以升级时替换 compose.yml 不会丢失 GPU 映射。',
    localCommandTitle: (n: number) => `${n}. 启动 Lumilio Photos 和 Lumi`,
    remoteComposeTitle: '1. 在另一台机器上保存 lumi.compose.yml',
    remoteCommandTitle: '2. 启动 Lumi',
    copy: '复制',
    copied: '已复制',
    download: '下载',
    copyFailed: '浏览器未允许复制，请手动选择文本复制。',
    networkContract: 'Lumi 使用 Linux host network，在局域网里通过 mDNS 广播自己；Lumilio Photos 自动发现它，不需要填写地址。',
    firstStart: '第一次启动会下载所选模型。用 docker exec <容器> lumi status --watch 查看下载和加载进度。',
    noServices: '尚未选择',
    back: '上一步',
    next: '下一步',
    backends: {
      cpu: {
        title: '没有 GPU / 不确定',
        badge: 'CPU',
        summary: '普通 NAS、ARM 主机和低功耗服务器的稳妥选择。',
        requirement: 'Linux amd64 或 arm64；无需额外驱动',
        included: 'LUMI_RUNTIME=cpu',
      },
      cuda: {
        title: 'NVIDIA GPU',
        badge: 'CUDA',
        summary: '独立显卡或 GPU 服务器。',
        requirement: 'Linux；NVIDIA 驱动与 NVIDIA Container Toolkit',
        included: 'LUMI_RUNTIME=cuda 与 gpus: all',
      },
      vulkan: {
        title: 'Intel / AMD GPU',
        badge: 'Vulkan',
        summary: '核显或 AMD 显卡，通过 Vulkan 加速。',
        requirement: 'Linux；主机存在 /dev/dri，驱动支持 Vulkan',
        included: 'LUMI_RUNTIME=vulkan 与 devices: [/dev/dri]',
      },
    },
    services: {
      siglip: { title: '图像语义分析', summary: '支持自然语言搜索和相似媒体分析' },
      face: { title: '人物识别', summary: '人脸检测、特征与聚类' },
      ocr: { title: 'OCR文字识别', summary: '识别图片、截图和文档文字' },
      bioclip: { title: 'BioCLIP物种识别', summary: '植物、动物和自然观察分类' },
    },
  },
  en: {
    eyebrow: 'Lumi · Docker wizard',
    title: 'Deploy a Lumi node for Lumen Intelligence',
    intro: 'Lumi is the inference node of Lumilio Photos. One image serves CPU, NVIDIA CUDA, and Vulkan; the wizard only writes LUMI_* environment variables and, for a GPU, the device passthrough.',
    steps: ['Location', 'Hardware', 'Capabilities', 'Review'],
    step: 'Step',
    placementTitle: 'Where will Lumi run?',
    placementIntro: 'You can use both: Lumilio Photos combines every node it finds and sends work to GPU nodes first.',
    placements: {
      local: {
        title: 'On the Lumilio Photos host',
        badge: 'compose.yml',
        summary: 'Starts the lumi service of compose.yml with the ml profile.',
      },
      remote: {
        title: 'On another machine on the LAN',
        badge: 'lumi.compose.yml',
        summary: 'For example a PC or server with a GPU, running the standalone lumi.compose.yml.',
      },
    },
    macNote: 'Docker on macOS cannot use Metal. On a Mac, use Lumilio Photos Desktop, or install Lumi natively with the script at lumi.lumilio.org.',
    hardwareTitle: 'Which hardware will Lumi use?',
    hardwareIntro: 'There is one image; for a GPU the wizard adds the device passthrough.',
    recommended: 'Choose this if unsure',
    requirements: 'Host requirements',
    included: 'The wizard adds',
    toolkit: 'Install the NVIDIA Container Toolkit',
    experimental: 'Experimental',
    servicesTitle: 'Choose model capabilities',
    servicesIntro: 'Image Semantic Analysis, Person Recognition, and OCR Text Recognition are on by default. BioCLIP Species Recognition needs more memory.',
    emptyServices: 'Select at least one model capability to continue.',
    fixedModel: 'Fixed model',
    semanticModel: 'Semantic model',
    speciesCatalog: 'Species catalog',
    regionTitle: 'Model download source',
    regionOtherTitle: 'Global (huggingface.co)',
    regionCnTitle: 'Mainland China (hf-mirror.com)',
    reviewTitle: 'Review and start',
    summaryPlacement: 'Location',
    summaryHardware: 'Hardware',
    summaryServices: 'Enabled capabilities',
    summaryResources: 'Resource guidance',
    resources: (disk: string, memory: string) => `About ${disk} GB of models · about ${memory} GB of memory`,
    localEnvTitle: '1. Add these lines to the .env next to compose.yml',
    localOverrideTitle: '2. Save compose.override.yml in the same directory',
    localOverrideNote: 'docker compose merges compose.override.yml automatically, so replacing compose.yml on an upgrade keeps the GPU passthrough.',
    localCommandTitle: (n: number) => `${n}. Start Lumilio Photos and Lumi`,
    remoteComposeTitle: '1. Save lumi.compose.yml on the other machine',
    remoteCommandTitle: '2. Start Lumi',
    copy: 'Copy',
    copied: 'Copied',
    download: 'Download',
    copyFailed: 'Clipboard access was denied. Select the text and copy it manually.',
    networkContract: 'Lumi uses Linux host networking and announces itself on the LAN with mDNS; Lumilio Photos finds it without an address.',
    firstStart: 'The first start downloads the selected models. Follow the download and loading with docker exec <container> lumi status --watch.',
    noServices: 'None selected',
    back: 'Back',
    next: 'Continue',
    backends: {
      cpu: {
        title: 'No GPU / not sure',
        badge: 'CPU',
        summary: 'A safe choice for ordinary NAS devices, ARM hosts, and low-power servers.',
        requirement: 'Linux amd64 or arm64; no additional driver',
        included: 'LUMI_RUNTIME=cpu',
      },
      cuda: {
        title: 'NVIDIA GPU',
        badge: 'CUDA',
        summary: 'A discrete GPU or a GPU server.',
        requirement: 'Linux; NVIDIA driver and the NVIDIA Container Toolkit',
        included: 'LUMI_RUNTIME=cuda and gpus: all',
      },
      vulkan: {
        title: 'Intel / AMD GPU',
        badge: 'Vulkan',
        summary: 'Integrated graphics or an AMD GPU, accelerated through Vulkan.',
        requirement: 'Linux; /dev/dri on the host and a Vulkan-capable driver',
        included: 'LUMI_RUNTIME=vulkan and devices: [/dev/dri]',
      },
    },
    services: {
      siglip: { title: 'Image Semantic Analysis', summary: 'Natural-language search and similar-media analysis' },
      face: { title: 'Person Recognition', summary: 'Face detection, embeddings, and clustering' },
      ocr: { title: 'OCR Text Recognition', summary: 'Recognize text in images, screenshots, and documents' },
      bioclip: { title: 'BioCLIP Species Recognition', summary: 'Classify plants, animals, and nature observations' },
    },
  },
} as const

const placementOrder: Placement[] = ['local', 'remote']
const backendOrder: Backend[] = ['cpu', 'cuda', 'vulkan']
const serviceOrder: Service[] = ['siglip', 'face', 'ocr', 'bioclip']
// Download size and memory estimate in GB, from Lumi's plan on the CPU.
const footprint = {
  siglip: { 'siglip2-base-patch16-224': [0.79, 1.5], 'siglip2-so400m-patch14-384': [2.31, 3.5] },
  face: [0.04, 0.3],
  ocr: [0.05, 0.5],
  bioclip: { TreeOfLife200MCore: [4.12, 4.5], TreeOfLife200M: [5.15, 5.5] },
} as const

const currentStep = ref(1)
const maxVisitedStep = ref(1)
const placement = ref<Placement>('local')
const backend = ref<Backend>('cpu')
const region = ref<Region>('other')
const services = reactive<Record<Service, boolean>>({
  siglip: true,
  face: true,
  ocr: true,
  bioclip: false,
})
const siglipModel = ref<keyof typeof footprint.siglip>('siglip2-base-patch16-224')
const bioclipDataset = ref<keyof typeof footprint.bioclip>('TreeOfLife200MCore')
const copyState = ref<CopyTarget | 'error' | null>(null)

const t = computed(() => messages[props.lang])
const selectedServices = computed(() => serviceOrder.filter((service) => services[service]))
const servicesValid = computed(() => selectedServices.value.length > 0)

// The variables of Lumi's container entrypoint (docker/README.md in the Lumi
// repository), as KEY=value pairs.
const environment = computed(() => {
  const pairs: [string, string][] = [
    ['LUMI_CAPABILITIES', selectedServices.value.join(',')],
    ['LUMI_RUNTIME', backend.value],
    ['LUMI_REGION', region.value],
  ]
  if (services.siglip) pairs.push(['LUMI_SIGLIP_MODEL', siglipModel.value])
  if (services.bioclip) pairs.push(['LUMI_BIOCLIP_DATASET', bioclipDataset.value])
  return pairs
})
const envFile = computed(() => environment.value.map(([key, value]) => `${key}=${value}\n`).join(''))

const gpuLines = computed(() => {
  if (backend.value === 'cuda') return ['gpus: all']
  if (backend.value === 'vulkan') return ['devices: [/dev/dri]']
  return []
})
const overrideFile = computed(() =>
  ['services:', '    lumi:', ...gpuLines.value.map((line) => `        ${line}`)].join('\n') + '\n',
)
const remoteComposeFile = computed(() => [
  '# A Lumi inference node for Lumilio Photos, generated by the Docker wizard.',
  'name: lumi',
  '',
  'services:',
  '    lumi:',
  `        image: ${__LUMI_IMAGE__}`,
  '        container_name: lumi',
  '        restart: unless-stopped',
  '        network_mode: host',
  '        environment:',
  ...environment.value.map(([key, value]) => `            ${key}: ${value}`),
  '        volumes:',
  '            - lumi-home:/lumi',
  ...gpuLines.value.map((line) => `        ${line}`),
  '',
  'volumes:',
  '    lumi-home:',
  '',
].join('\n'))
const command = computed(() =>
  placement.value === 'local'
    ? 'docker compose --profile ml up -d'
    : 'docker compose -f lumi.compose.yml up -d',
)

const resourceSummary = computed(() => {
  let disk = 0
  let memory = 0
  const add = ([d, m]: readonly [number, number]) => {
    disk += d
    memory += m
  }
  if (services.siglip) add(footprint.siglip[siglipModel.value])
  if (services.face) add(footprint.face)
  if (services.ocr) add(footprint.ocr)
  if (services.bioclip) add(footprint.bioclip[bioclipDataset.value])
  return t.value.resources(disk.toFixed(1), Math.ceil(memory).toString())
})
const selectedServiceLabels = computed(() =>
  selectedServices.value.map((service) => t.value.services[service].title).join(props.lang === 'en' ? ', ' : '、'),
)

function goToStep(step: number) {
  if (step < 1 || step > maxVisitedStep.value) return
  currentStep.value = step
  copyState.value = null
}

function nextStep() {
  if (currentStep.value === 3 && !servicesValid.value) return
  const next = Math.min(4, currentStep.value + 1)
  currentStep.value = next
  maxVisitedStep.value = Math.max(maxVisitedStep.value, next)
  copyState.value = null
}

function previousStep() {
  currentStep.value = Math.max(1, currentStep.value - 1)
  copyState.value = null
}

function text(target: CopyTarget) {
  if (target === 'env') return envFile.value
  if (target === 'override') return overrideFile.value
  if (target === 'compose') return remoteComposeFile.value
  return command.value
}

async function copyText(target: CopyTarget) {
  try {
    await navigator.clipboard.writeText(text(target))
    copyState.value = target
    window.setTimeout(() => {
      if (copyState.value === target) copyState.value = null
    }, 1800)
  } catch {
    copyState.value = 'error'
  }
}

function download(target: CopyTarget, fileName: string) {
  const blob = new Blob([text(target)], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = fileName
  anchor.click()
  URL.revokeObjectURL(url)
}
</script>

<template>
  <section class="compose-tool" aria-labelledby="compose-tool-title">
    <header class="compose-heading">
      <span class="compose-kicker"><ServerCog :size="16" /> {{ t.eyebrow }}</span>
      <h3 id="compose-tool-title">{{ t.title }}</h3>
      <p>{{ t.intro }}</p>
    </header>

    <nav class="stepper" :aria-label="t.title">
      <button
        v-for="(label, index) in t.steps"
        :key="label"
        type="button"
        :class="{ active: currentStep === index + 1, complete: maxVisitedStep > index + 1 }"
        :disabled="maxVisitedStep < index + 1"
        @click="goToStep(index + 1)"
      >
        <span>{{ maxVisitedStep > index + 1 ? '✓' : index + 1 }}</span>
        <small>{{ label }}</small>
      </button>
    </nav>

    <div class="step-content">
      <section v-if="currentStep === 1" class="wizard-panel">
        <div class="panel-heading">
          <span>{{ t.step }} 1 / 4</span>
          <h4>{{ t.placementTitle }}</h4>
          <p>{{ t.placementIntro }}</p>
        </div>

        <div class="choice-grid region-grid" role="radiogroup" :aria-label="t.placementTitle">
          <button
            v-for="option in placementOrder"
            :key="option"
            type="button"
            class="choice-card"
            :class="{ selected: placement === option }"
            role="radio"
            :aria-checked="placement === option"
            @click="placement = option"
          >
            <span class="choice-topline">
              <span class="choice-badge">{{ t.placements[option].badge }}</span>
              <Check v-if="placement === option" :size="17" />
            </span>
            <strong>{{ t.placements[option].title }}</strong>
            <span>{{ t.placements[option].summary }}</span>
          </button>
        </div>
        <p class="first-start">{{ t.macNote }}</p>
      </section>

      <section v-else-if="currentStep === 2" class="wizard-panel">
        <div class="panel-heading">
          <span>{{ t.step }} 2 / 4</span>
          <h4>{{ t.hardwareTitle }}</h4>
          <p>{{ t.hardwareIntro }}</p>
        </div>

        <div class="choice-grid backend-grid" role="radiogroup" :aria-label="t.hardwareTitle">
          <button
            v-for="option in backendOrder"
            :key="option"
            type="button"
            class="choice-card"
            :class="{ selected: backend === option }"
            role="radio"
            :aria-checked="backend === option"
            @click="backend = option"
          >
            <span class="choice-topline">
              <span class="choice-badge">{{ t.backends[option].badge }}</span>
              <span v-if="option === 'cpu'" class="recommended">{{ t.recommended }}</span>
              <span v-else-if="option === 'vulkan'" class="recommended">{{ t.experimental }}</span>
              <Check v-else-if="backend === option" :size="17" />
            </span>
            <strong>{{ t.backends[option].title }}</strong>
            <span>{{ t.backends[option].summary }}</span>
          </button>
        </div>

        <div class="selection-details">
          <dl>
            <div><dt>{{ t.requirements }}</dt><dd>{{ t.backends[backend].requirement }}</dd></div>
            <div><dt>{{ t.included }}</dt><dd>{{ t.backends[backend].included }}</dd></div>
          </dl>
          <a
            v-if="backend === 'cuda'"
            href="https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html"
            target="_blank"
            rel="noreferrer"
          >{{ t.toolkit }} ↗</a>
        </div>
      </section>

      <section v-else-if="currentStep === 3" class="wizard-panel">
        <div class="panel-heading">
          <span>{{ t.step }} 3 / 4</span>
          <h4>{{ t.servicesTitle }}</h4>
          <p>{{ t.servicesIntro }}</p>
        </div>

        <div class="service-grid">
          <article
            v-for="service in serviceOrder"
            :key="service"
            class="service-card"
            :class="{ selected: services[service] }"
          >
            <button
              type="button"
              class="service-toggle"
              :aria-pressed="services[service]"
              @click="services[service] = !services[service]"
            >
              <span class="check-box"><Check v-if="services[service]" :size="15" /></span>
              <span><strong>{{ t.services[service].title }}</strong><small>{{ t.services[service].summary }}</small></span>
            </button>

            <label v-if="service === 'siglip' && services.siglip">
              <span>{{ t.semanticModel }}</span>
              <select v-model="siglipModel">
                <option value="siglip2-base-patch16-224">SigLIP 2 Base · 224</option>
                <option value="siglip2-so400m-patch14-384">SigLIP 2 SO400M · 384</option>
              </select>
            </label>
            <label v-else-if="service === 'bioclip' && services.bioclip">
              <span>{{ t.speciesCatalog }}</span>
              <select v-model="bioclipDataset">
                <option value="TreeOfLife200MCore">TreeOfLife200M Core</option>
                <option value="TreeOfLife200M">TreeOfLife200M Full</option>
              </select>
            </label>
            <p v-else-if="services[service]" class="fixed-model">
              {{ t.fixedModel }} · {{ service === 'face' ? 'YuNet + SFace' : 'PP-OCRv6 tiny' }}
            </p>
          </article>
        </div>
        <p v-if="!servicesValid" class="validation-error" role="alert">{{ t.emptyServices }}</p>

        <div class="custom-panel">
          <div class="custom-heading"><strong>{{ t.regionTitle }}</strong></div>
          <div class="choice-grid region-grid" role="radiogroup" :aria-label="t.regionTitle">
            <button
              type="button"
              class="choice-card"
              :class="{ selected: region === 'other' }"
              role="radio"
              :aria-checked="region === 'other'"
              @click="region = 'other'"
            >
              <span class="choice-topline"><span class="choice-badge">GLOBAL</span><Check v-if="region === 'other'" :size="17" /></span>
              <strong>{{ t.regionOtherTitle }}</strong>
            </button>
            <button
              type="button"
              class="choice-card"
              :class="{ selected: region === 'cn' }"
              role="radio"
              :aria-checked="region === 'cn'"
              @click="region = 'cn'"
            >
              <span class="choice-topline"><span class="choice-badge">CN</span><Check v-if="region === 'cn'" :size="17" /></span>
              <strong>{{ t.regionCnTitle }}</strong>
            </button>
          </div>
        </div>
      </section>

      <section v-else class="wizard-panel review-panel">
        <div class="panel-heading">
          <span>{{ t.step }} 4 / 4</span>
          <h4>{{ t.reviewTitle }}</h4>
        </div>

        <dl class="review-summary">
          <div><dt>{{ t.summaryPlacement }}</dt><dd>{{ t.placements[placement].title }}</dd></div>
          <div><dt>{{ t.summaryHardware }}</dt><dd>{{ t.backends[backend].badge }} · {{ t.backends[backend].title }}</dd></div>
          <div><dt>{{ t.summaryServices }}</dt><dd>{{ selectedServiceLabels || t.noServices }}</dd></div>
          <div><dt>{{ t.summaryResources }}</dt><dd>{{ resourceSummary }}</dd></div>
        </dl>

        <template v-if="placement === 'local'">
          <h5>{{ t.localEnvTitle }}</h5>
          <div class="file-block">
            <pre><code>{{ envFile }}</code></pre>
            <button type="button" @click="copyText('env')">
              <Check v-if="copyState === 'env'" :size="16" /><Clipboard v-else :size="16" />
              {{ copyState === 'env' ? t.copied : t.copy }}
            </button>
          </div>
          <template v-if="gpuLines.length">
            <h5>{{ t.localOverrideTitle }}</h5>
            <div class="file-block">
              <pre><code>{{ overrideFile }}</code></pre>
              <button type="button" @click="download('override', 'compose.override.yml')">
                <Download :size="16" /> {{ t.download }}
              </button>
            </div>
            <p class="env-note">{{ t.localOverrideNote }}</p>
          </template>
          <h5>{{ t.localCommandTitle(gpuLines.length ? 3 : 2) }}</h5>
        </template>
        <template v-else>
          <h5>{{ t.remoteComposeTitle }}</h5>
          <div class="file-block">
            <pre><code>{{ remoteComposeFile }}</code></pre>
            <button type="button" @click="download('compose', 'lumi.compose.yml')">
              <Download :size="16" /> {{ t.download }}
            </button>
          </div>
          <h5>{{ t.remoteCommandTitle }}</h5>
        </template>

        <div class="command-row">
          <code>{{ command }}</code>
          <button type="button" @click="copyText('command')">
            <Check v-if="copyState === 'command'" :size="16" /><Clipboard v-else :size="16" />
            {{ copyState === 'command' ? t.copied : t.copy }}
          </button>
        </div>
        <p v-if="copyState === 'error'" class="validation-error" role="status">{{ t.copyFailed }}</p>

        <p class="network-contract">{{ t.networkContract }}</p>
        <p class="first-start">{{ t.firstStart }}</p>
      </section>
    </div>

    <footer class="wizard-footer">
      <button v-if="currentStep > 1" type="button" class="back" @click="previousStep">← {{ t.back }}</button>
      <span v-else />
      <button
        v-if="currentStep < 4"
        type="button"
        class="next"
        :disabled="currentStep === 3 && !servicesValid"
        @click="nextStep"
      >{{ t.next }} →</button>
    </footer>
  </section>
</template>

<style scoped>
.compose-tool { margin: 28px 0; overflow: hidden; border: 1px solid var(--vp-c-divider); border-radius: 14px; background: var(--vp-c-bg); }
.compose-heading { padding: 24px 24px 20px; border-bottom: 1px solid var(--vp-c-divider); background: var(--vp-c-bg-soft); }
.compose-heading h3 { margin: 7px 0 6px; border: 0; font-size: 22px; line-height: 1.3; }
.compose-heading p, .panel-heading p { max-width: 720px; margin: 0; color: var(--vp-c-text-2); font-size: 14px; line-height: 1.55; }
.compose-kicker { display: inline-flex; align-items: center; gap: 7px; color: var(--vp-c-brand-1); font-size: 13px; font-weight: 700; }
.stepper { display: grid; grid-template-columns: repeat(4, 1fr); padding: 0 18px; border-bottom: 1px solid var(--vp-c-divider); }
.stepper button { position: relative; display: flex; align-items: center; gap: 8px; border: 0; padding: 14px 6px; color: var(--vp-c-text-3); background: transparent; cursor: pointer; }
.stepper button::after { position: absolute; right: 6px; bottom: -1px; left: 6px; height: 2px; content: ''; background: transparent; }
.stepper button.active { color: var(--vp-c-brand-1); }
.stepper button.active::after { background: var(--vp-c-brand-1); }
.stepper button.complete { color: var(--vp-c-text-2); }
.stepper button:disabled { cursor: default; opacity: .5; }
.stepper button > span { display: grid; width: 24px; height: 24px; flex: 0 0 auto; place-items: center; border: 1px solid currentColor; border-radius: 50%; font-size: 11px; font-weight: 750; }
.stepper small { overflow: hidden; font-size: 12px; font-weight: 650; text-overflow: ellipsis; white-space: nowrap; }
.step-content { min-height: 440px; }
.wizard-panel { padding: 24px; }
.panel-heading > span { color: var(--vp-c-brand-1); font-size: 11px; font-weight: 750; letter-spacing: .05em; text-transform: uppercase; }
.panel-heading h4 { margin: 5px 0 5px; font-size: 19px; line-height: 1.35; }
.choice-grid { display: grid; gap: 12px; margin-top: 20px; }
.backend-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.region-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); max-width: 680px; }
.choice-card { min-width: 0; border: 1px solid var(--vp-c-divider); border-radius: 10px; padding: 16px; color: var(--vp-c-text-1); background: var(--vp-c-bg); text-align: left; cursor: pointer; transition: border-color .18s ease, background-color .18s ease, transform .18s ease; }
.choice-card:hover { border-color: var(--vp-c-brand-1); transform: translateY(-1px); }
.choice-card:focus-visible, .service-toggle:focus-visible, .wizard-footer button:focus-visible, .file-block button:focus-visible, .command-row button:focus-visible { outline: 2px solid var(--vp-c-brand-1); outline-offset: 2px; }
.choice-card.selected { border-color: var(--vp-c-brand-1); background: var(--vp-c-brand-soft); }
.choice-topline { display: flex; min-height: 22px; align-items: center; justify-content: space-between; gap: 8px; color: var(--vp-c-brand-1); }
.choice-badge { font-family: var(--vp-font-family-mono); font-size: 11px; font-weight: 750; letter-spacing: .04em; text-transform: uppercase; }
.recommended { color: var(--vp-c-text-3); font-size: 11px; font-weight: 600; }
.choice-card > strong { display: block; margin-top: 9px; font-size: 15px; }
.choice-card > span:last-child { display: block; margin-top: 6px; color: var(--vp-c-text-2); font-size: 13px; line-height: 1.45; }
.selection-details { margin-top: 16px; padding: 16px; border: 1px solid var(--vp-c-divider); border-radius: 10px; background: var(--vp-c-bg-soft); }
.selection-details dl { display: grid; gap: 7px; margin: 0; }
.selection-details dl div { display: grid; grid-template-columns: 108px minmax(0, 1fr); gap: 12px; font-size: 13px; line-height: 1.5; }
.selection-details dt, .review-summary dt { color: var(--vp-c-text-3); font-weight: 650; }
.selection-details dd, .review-summary dd { margin: 0; }
.selection-details a { display: inline-block; margin-top: 10px; font-size: 13px; font-weight: 650; }
.custom-panel { margin-top: 16px; padding: 17px; border: 1px solid var(--vp-c-divider); border-radius: 10px; background: var(--vp-c-bg-soft); }
.custom-heading { display: flex; flex-direction: column; gap: 3px; }
.custom-heading strong { font-size: 14px; }
.custom-heading span { color: var(--vp-c-text-2); font-size: 12px; line-height: 1.45; }
.service-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; margin-top: 14px; }
.service-card { overflow: hidden; border: 1px solid var(--vp-c-divider); border-radius: 9px; background: var(--vp-c-bg); }
.service-card.selected { border-color: var(--vp-c-brand-1); }
.service-toggle { display: grid; width: 100%; grid-template-columns: 20px minmax(0, 1fr); gap: 9px; border: 0; padding: 13px; color: var(--vp-c-text-1); background: transparent; text-align: left; cursor: pointer; }
.check-box { display: grid; width: 18px; height: 18px; place-items: center; border: 1px solid var(--vp-c-divider); border-radius: 5px; color: white; }
.service-card.selected .check-box { border-color: var(--vp-c-brand-1); background: var(--vp-c-brand-1); }
.service-toggle strong, .service-toggle small { display: block; }
.service-toggle strong { font-size: 13px; }
.service-toggle small { margin-top: 3px; color: var(--vp-c-text-3); font-size: 11px; line-height: 1.4; }
.service-card label, .fixed-model { display: flex; align-items: center; justify-content: space-between; gap: 9px; margin: 0; padding: 0 13px 13px 42px; color: var(--vp-c-text-3); font-size: 11px; }
.service-card select { min-width: 0; max-width: 190px; border: 1px solid var(--vp-c-divider); border-radius: 6px; padding: 5px 7px; color: var(--vp-c-text-1); background: var(--vp-c-bg); font: inherit; }
.review-summary { margin: 20px 0 0; padding: 17px; border: 1px solid var(--vp-c-divider); border-radius: 10px; background: var(--vp-c-bg-soft); }
.review-summary { display: grid; gap: 9px; }
.review-summary div { display: grid; grid-template-columns: 105px minmax(0, 1fr); gap: 12px; font-size: 12px; line-height: 1.5; }
.network-contract, .first-start, .env-note { margin: 14px 0 0; padding: 12px 14px; color: var(--vp-c-text-2); background: var(--vp-c-bg-soft); font-size: 12px; line-height: 1.5; }
.network-contract { border-left: 3px solid var(--vp-c-brand-1); }
.first-start { margin-top: 8px; }
.env-note { margin-top: 8px; border-left: 3px solid var(--vp-c-brand-1); }
.command-row button, .wizard-footer button { display: inline-flex; align-items: center; justify-content: center; gap: 7px; border: 1px solid var(--vp-c-divider); border-radius: 8px; padding: 9px 13px; color: var(--vp-c-text-1); background: var(--vp-c-bg); font-size: 13px; font-weight: 700; cursor: pointer; }
.wizard-footer .next { border-color: var(--vp-c-brand-1); color: var(--vp-c-bg); background: var(--vp-c-brand-1); }
.command-row { display: flex; align-items: center; justify-content: space-between; gap: 14px; margin-top: 10px; padding: 10px 10px 10px 14px; border: 1px solid var(--vp-c-divider); border-radius: 9px; background: var(--vp-code-block-bg); }
.command-row code { overflow-wrap: anywhere; color: var(--vp-c-text-1); font-size: 11px; }
.command-row button { flex: 0 0 auto; padding: 7px 10px; }
.validation-error { margin: 10px 0 0; color: var(--vp-c-danger-1); font-size: 12px; }
.wizard-footer { display: flex; min-height: 63px; align-items: center; justify-content: space-between; gap: 12px; padding: 12px 24px; border-top: 1px solid var(--vp-c-divider); background: var(--vp-c-bg-soft); }
.wizard-footer button:disabled { cursor: not-allowed; opacity: .45; }

.review-panel h5 { margin: 20px 0 8px; font-size: 13px; }
.file-block { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; padding: 12px 12px 12px 14px; border: 1px solid var(--vp-c-divider); border-radius: 9px; background: var(--vp-code-block-bg); }
.file-block pre { margin: 0; min-width: 0; overflow: auto; background: transparent; }
.file-block code { font-size: 11px; line-height: 1.5; }
.file-block button { display: inline-flex; flex: 0 0 auto; align-items: center; gap: 7px; border: 1px solid var(--vp-c-divider); border-radius: 8px; padding: 7px 10px; color: var(--vp-c-text-1); background: var(--vp-c-bg); font-size: 13px; font-weight: 700; cursor: pointer; }
.custom-panel .region-grid { margin-top: 12px; }

@media (max-width: 760px) {
  .backend-grid, .service-grid { grid-template-columns: 1fr; }
  .stepper { padding: 0 8px; }
  .stepper button { justify-content: center; }
  .stepper small { display: none; }
  .selection-details dl div, .review-summary div { grid-template-columns: 1fr; gap: 2px; }
  .region-grid { grid-template-columns: 1fr; }
}

@media (max-width: 480px) {
  .compose-heading, .wizard-panel { padding-right: 16px; padding-left: 16px; }
  .wizard-footer { padding-right: 16px; padding-left: 16px; }
  .file-block, .command-row { align-items: stretch; flex-direction: column; }
  .service-card label, .fixed-model { align-items: stretch; flex-direction: column; padding-left: 42px; }
  .service-card select { max-width: none; }
}

@media (prefers-reduced-motion: reduce) {
  .choice-card { transition: none; }
}
</style>
