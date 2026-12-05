import { AdminGate } from "@/components/admin-gate";

// Every page in this group renders only after GET /v1/me shows plm-admin. The API still
// refuses each admin call on its own.
export default function AdministrationLayout({ children }: { children: React.ReactNode }) {
  return <AdminGate>{children}</AdminGate>;
}
