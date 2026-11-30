// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

import { useState } from "react";
import { Button } from "@/components/Button";
import { cx } from "../../lib/cx";
import { clsx } from "clsx";
import { Thing } from "@lumilio/ui";

export function Fail() {
  return <Button className={cx("x")}>{useState}</Button>;
}
