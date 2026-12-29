// The console imports exactly this module (manifest `ui.entry`, served at
// /api/v1/plugins/<id>/ui/index.js). Manifest API 1.1
// pages name their components through `ui.pages[].component`, which is how
// "LivePage" fills the page "/now". The plugin fills no console slot.
// React and the SDK stay external;
// this file must export components only, nothing with side effects.
export { LivePage } from "./LivePage";
export { WorkPage } from "./WorkPage";
export { SettingsPage } from "./SettingsPage";
export { NotFoundPage } from "./NotFoundPage";
