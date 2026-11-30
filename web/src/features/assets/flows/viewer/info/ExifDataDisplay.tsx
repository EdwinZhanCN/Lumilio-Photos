import { Spinner } from "@lumilio/ui";
import { DefinitionList } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";

type ExifDataDisplayProps = {
  exifData: Record<string, any> | null;
  isLoading: boolean;
};

// Helper function to format EXIF values for better readability
const formatExifValue = (
  key: string,
  value: any,
  options: {
    naText: string;
    locale: string;
  },
): string => {
  if (value === null || value === undefined || value === "") return options.naText;
  if (typeof value === "string" && value.trim() === "") return options.naText;

  if (key.toLowerCase().includes("date") && !isNaN(new Date(value).getTime())) {
    return new Date(value).toLocaleString(options.locale);
  }
  if (
    key.toLowerCase().includes("exposuretime") &&
    typeof value === "number" &&
    value > 0 &&
    value < 1
  ) {
    return `1/${Math.round(1 / value)}`;
  }
  if (typeof value === "number") {
    return Number.isInteger(value) ? value.toString() : value.toFixed(2);
  }
  if (typeof value === "object") {
    return JSON.stringify(value, null, 2);
  }
  return String(value);
};

// Function to process and clean the raw EXIF data object
const processExifData = (rawExif: Record<string, any> | any[] | null): [string, any][] => {
  // 1. Handle null or empty input immediately
  if (!rawExif || (Array.isArray(rawExif) && rawExif.length === 0)) {
    return [];
  }

  let dataToProcess: Record<string, any> = {};

  // 2. Determine the actual data object to process in a type-safe way
  if (Array.isArray(rawExif)) {
    // If the input is an array, we assume the first element is our data
    dataToProcess = rawExif[0] ?? {};
  } else if (typeof rawExif === "object" && rawExif !== null) {
    // If it's an object, check for the special 'data' property
    if ("data" in rawExif && rawExif.data) {
      try {
        // Handle cases where 'data' might be a JSON string
        const parsed = typeof rawExif.data === "string" ? JSON.parse(rawExif.data) : rawExif.data;

        // The parsed data could also be an array
        dataToProcess = Array.isArray(parsed) && parsed.length > 0 ? parsed[0] : parsed;
      } catch (e) {
        // If parsing fails, use the parent object but exclude the problematic 'data' field
        const rest = { ...(rawExif as Record<string, any>) };
        delete rest.data;
        dataToProcess = rest;
        throw new Error(`Failed to parse EXIF data: ${String(e)}`);
      }
    } else {
      // It's a regular object without a 'data' property
      dataToProcess = rawExif;
    }
  }

  // 3. Filter and sort the final data object's entries
  const excludedKeys = ["success", "error", "exitcode", "sourcefile", "directory"];

  if (typeof dataToProcess !== "object" || dataToProcess === null) {
    return [];
  }

  return Object.entries(dataToProcess)
    .filter(([key]) => !excludedKeys.some((exKey) => key.toLowerCase().includes(exKey)))
    .sort((a, b) => a[0].localeCompare(b[0]));
};

/** Saves the raw EXIF as a JSON file. */
export function downloadExifJson(exifData: Record<string, any> | null) {
  try {
    const blob = new Blob([JSON.stringify(exifData ?? {}, null, 2)], {
      type: "application/json",
    });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "exif.json";
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  } catch {
    // Non-fatal: ignore download errors
  }
}

/** The number of fields {@link ExifDataDisplay} will list. */
export function countExifFields(exifData: Record<string, any> | null): number {
  try {
    return processExifData(exifData).length;
  } catch {
    return 0;
  }
}

/** Every stored EXIF field as a definition list: the field name, then its value. */
export function ExifDataDisplay({ exifData, isLoading }: ExifDataDisplayProps) {
  const { t, i18n } = useI18n();
  const entries = processExifData(exifData);

  if (isLoading && !exifData) {
    return (
      <p className="flex items-center gap-2 text-body text-fg-muted">
        <Spinner size={16} label={null} />
        {t("studio.exif.extracting")}
      </p>
    );
  }

  if (entries.length === 0) {
    return <p className="text-body text-fg-muted">{t("studio.exif.empty")}</p>;
  }

  return (
    <DefinitionList
      labelWidth={160}
      items={entries.map(([key, value]) => ({
        label: key,
        value: (
          <span className="font-mono text-mono break-words">
            {formatExifValue(key, value, {
              naText: t("common.na"),
              locale: i18n.resolvedLanguage || i18n.language,
            })}
          </span>
        ),
      }))}
    />
  );
}
