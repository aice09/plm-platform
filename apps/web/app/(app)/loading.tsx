import { Skeleton } from "@/components/ui/skeleton";

// Shown inside the app shell while a page's data loads.
export default function Loading() {
  return (
    <div role="status" className="grid gap-6">
      <span className="sr-only">Loading</span>
      <Skeleton className="h-8 w-56" />
      <Skeleton className="h-64 w-full" />
    </div>
  );
}
