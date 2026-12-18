import { PropertiesEditor, type PropPair } from "@/components/properties-editor";
import { Button } from "@/components/ui/button";

export function RelationshipPropertiesEditor({
  kind,
  pairs,
  onChange,
}: {
  kind: string;
  pairs: PropPair[];
  onChange: (pairs: PropPair[]) => void;
}) {
  const supported = ["depends_on", "hosts", "routes_to"].includes(kind);
  const addPolicy = (role?: "primary" | "standby") => {
    const value = JSON.stringify({
      group: "backend",
      min_available: 1,
      ...(role ? { role } : {}),
    });
    const existing = pairs.find((p) => p.key.trim() === "availability");
    onChange(
      existing
        ? pairs.map((p) => (p === existing ? { ...p, value } : p))
        : [...pairs, { id: -1, key: "availability", value }],
    );
  };
  const hasPolicy = pairs.some((p) => p.key.trim() === "availability");
  return (
    <div className="space-y-2">
      {supported && (
        <div className="space-y-2 rounded-md border border-border p-3 text-xs">
          <p className="font-medium">Availability policy</p>
          <p className="text-muted-foreground">
            Give alternative edges of the same consumer and kind the same group and minimum
            available count. For failover, configure one primary and one or more standbys.
          </p>
          {!hasPolicy && (
            <div className="flex flex-wrap gap-1">
              <Button size="sm" variant="outline" type="button" onClick={() => addPolicy()}>
                Redundancy / quorum
              </Button>
              <Button
                size="sm"
                variant="outline"
                type="button"
                onClick={() => addPolicy("primary")}
              >
                Primary
              </Button>
              <Button
                size="sm"
                variant="outline"
                type="button"
                onClick={() => addPolicy("standby")}
              >
                Standby
              </Button>
            </div>
          )}
        </div>
      )}
      <PropertiesEditor pairs={pairs} onChange={onChange} />
    </div>
  );
}
