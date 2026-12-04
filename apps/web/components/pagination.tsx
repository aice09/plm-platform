import Link from "next/link";
import { buttonVariants } from "@/components/ui/button";
import { cn } from "@/lib/utils";

/** Keyset pagination: the API gives a next cursor only, so there is no "previous" link. */
export function CursorPagination({
  basePath,
  params,
  nextCursor,
}: {
  basePath: string;
  params: Record<string, string | undefined>;
  nextCursor?: string;
}) {
  if (!nextCursor) return null;
  const qs = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v) qs.set(k, v);
  qs.set("cursor", nextCursor);
  return (
    <nav aria-label="Pagination" className="mt-4 flex justify-end">
      <Link href={`${basePath}?${qs.toString()}`} className={cn(buttonVariants({ variant: "outline" }))}>
        Next page
      </Link>
    </nav>
  );
}
