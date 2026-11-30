// The transition list names what moves, or covers it.
const popup =
  "origin-(--transform-origin) transition-[opacity,scale] duration-base " +
  "data-starting-style:scale-95 data-ending-style:scale-95";

export function Fixture() {
  return (
    <>
      <div className={popup} />
      <div className="transition-transform data-starting-style:translate-x-full" />
      <button className="transition-[background-color,scale] active:scale-[0.97]" />
      <span className="scale-0 transition-[opacity]" />
      <i className="transition-all hover:rotate-90" />
    </>
  );
}
