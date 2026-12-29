// The layout kit, on one import line for the pages:
//   import { Card, Field, FieldGrid, Table } from "./components";
// Only components live here, plus COLUMN_LABEL_STYLE — the one label face a page
// needs to pass back into Field — and only styles hoisted verbatim from the pages;
// see each file's header for where its values came from.
export { Card } from "./Card";
export { COLUMN_LABEL_STYLE, Field } from "./Field";
export { FieldGrid } from "./FieldGrid";
export { Table } from "./Table";
