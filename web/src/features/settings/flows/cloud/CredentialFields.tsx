import { Field, Input, PasswordInput, Select } from "@lumilio/ui";
import { createProviderTextResolver, type CloudProviderField } from "@/features/cloud";
import type { CloudCredentialFormValues } from "../../model/cloudCredentialForm";

interface CredentialFieldsProps {
  fields: CloudProviderField[];
  values: CloudCredentialFormValues;
  onChange: (name: string, value: string) => void;
  disabled: boolean;
  providerText: ReturnType<typeof createProviderTextResolver>;
}

/** The provider-described inputs of a credential or of its verification challenge. */
export function CredentialFields({
  fields,
  values,
  onChange,
  disabled,
  providerText,
}: CredentialFieldsProps) {
  return (
    <>
      {fields.map((field) => {
        if (!field.name) return null;
        const name = field.name;
        const value = values[name] ?? "";
        const label = providerText(field.label);
        const hint = field.help_text ? providerText(field.help_text) : undefined;
        return (
          <Field key={name} label={label} hint={hint} required={field.required} disabled={disabled}>
            {field.type === "select" ? (
              <Select
                aria-label={label}
                value={value}
                onValueChange={(next) => onChange(name, next)}
                options={(field.options ?? []).map((option) => ({
                  value: option.value ?? "",
                  label: providerText(option.label) || option.value || "",
                }))}
              />
            ) : field.type === "password" ? (
              <PasswordInput
                autoComplete={field.autocomplete}
                placeholder={providerText(field.placeholder) || undefined}
                value={value}
                onChange={(event) => onChange(name, event.target.value)}
              />
            ) : (
              <Input
                type={field.type || "text"}
                autoComplete={field.autocomplete}
                placeholder={providerText(field.placeholder) || undefined}
                value={value}
                onChange={(event) => onChange(name, event.target.value)}
              />
            )}
          </Field>
        );
      })}
    </>
  );
}
