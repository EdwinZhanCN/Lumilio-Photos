// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

import { useState } from "react";
import { createPortal } from "react-dom";
import { Dialog } from "@base-ui/react/dialog";
import { X } from "lucide-react";
import { cx } from "../cx";
import "./pass.css";

export function Pass() {
  return <Dialog.Root>{createPortal(<X className={cx("size-4")} />, document.body)}{useState}</Dialog.Root>;
}
