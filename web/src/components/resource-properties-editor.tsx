import { useId } from "react";
import { PropertiesEditor, type PropPair } from "@/components/properties-editor";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const IP_FIELDS = [
  { key: "private_ip", label: "Private IP", placeholder: "10.0.1.11" },
  { key: "public_ip", label: "Public IP", placeholder: "203.0.113.10" },
];

const CIDR_FIELDS = [{ key: "cidr", label: "CIDR", placeholder: "10.0.2.0/24" }];

const ADDRESS_FIELDS_BY_KIND: Record<
  string,
  { key: string; label: string; placeholder: string }[]
> = {
  server: IP_FIELDS,
  vm: IP_FIELDS,
  container: IP_FIELDS,
  firewall: IP_FIELDS,
  network: CIDR_FIELDS,
  subnet: CIDR_FIELDS,
  load_balancer: [
    { key: "vip", label: "Virtual IP (VIP)", placeholder: "203.0.113.10" },
    ...IP_FIELDS,
  ],
};

export function ResourcePropertiesEditor({
  kind,
  pairs,
  onChange,
  label = "Properties",
}: {
  kind: string;
  pairs: PropPair[];
  onChange: (pairs: PropPair[]) => void;
  label?: string;
}) {
  const id = useId();
  const fields = ADDRESS_FIELDS_BY_KIND[kind] ?? [];
  const setAddress = (key: string, value: string) => {
    const existing = pairs.find((p) => p.key.trim() === key);
    if (!value) {
      onChange(pairs.filter((p) => p.key.trim() !== key));
    } else if (existing) {
      onChange(pairs.map((p) => (p === existing ? { ...p, value } : p)));
    } else {
      onChange([...pairs, { id: Math.min(0, ...pairs.map((p) => p.id)) - 1, key, value }]);
    }
  };

  return (
    <>
      {fields.map((field) => (
        <div
          key={field.key}
          className={fields.length === 1 ? "col-span-2 space-y-1.5" : "space-y-1.5"}
        >
          <Label htmlFor={`${id}-${field.key}`}>{field.label}</Label>
          <Input
            id={`${id}-${field.key}`}
            className="font-mono"
            placeholder={field.placeholder}
            value={pairs.find((p) => p.key.trim() === field.key)?.value ?? ""}
            onChange={(event) => setAddress(field.key, event.target.value)}
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
          />
        </div>
      ))}
      <div className="col-span-2 space-y-1.5">
        <Label>{label}</Label>
        <PropertiesEditor
          pairs={pairs}
          onChange={onChange}
          hiddenKeys={fields.map((field) => field.key)}
        />
      </div>
    </>
  );
}
