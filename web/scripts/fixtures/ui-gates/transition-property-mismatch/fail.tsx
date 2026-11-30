// Each class list animates a property its own transition list leaves out.
const popup =
  "origin-(--transform-origin) transition-[opacity,transform] duration-base " +
  "data-starting-style:scale-95 data-ending-style:scale-95";

const drawer = `transition-[opacity] data-starting-style:translate-x-full ${popup}`;

export function Fixture() {
  return (
    <>
      <div className={popup} />
      <div className={drawer} />
      <button className="transition-[background-color,transform] active:scale-[0.97]" />
      <span className="transition-opacity group-open:rotate-90" />
    </>
  );
}
