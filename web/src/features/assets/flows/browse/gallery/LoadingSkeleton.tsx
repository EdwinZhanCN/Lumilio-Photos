/**
 * The wall while its first page loads: static blocks where the first rows
 * will be. It does not shimmer; the pictures simply appear.
 */
export default function PhotosLoadingSkeleton() {
  return (
    <div className="flex w-full flex-col gap-0.5" aria-hidden="true">
      <div className="mb-1.5 h-4 w-24 bg-bg-sunken" />
      <div className="flex gap-0.5">
        <div className="h-44 w-72 bg-bg-sunken" />
        <div className="h-44 w-44 bg-bg-sunken" />
        <div className="h-44 w-60 bg-bg-sunken" />
        <div className="hidden h-44 w-56 md:block bg-bg-sunken" />
        <div className="hidden h-44 w-40 lg:block bg-bg-sunken" />
      </div>
      <div className="flex gap-0.5">
        <div className="h-44 w-52 bg-bg-sunken" />
        <div className="h-44 w-80 bg-bg-sunken" />
        <div className="h-44 w-44 bg-bg-sunken" />
        <div className="hidden h-44 w-60 md:block bg-bg-sunken" />
      </div>
    </div>
  );
}
