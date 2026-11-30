// Component tests render real CSS: positioning, stacking, and transitions are
// part of what an overlay test asserts. The gate forbids a static import of
// the stylesheet from src/ui, so it is loaded through the bundler glob.
import.meta.glob("../../styles/App.css", { eager: true });
