// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

import { Button, Dialog } from "@lumilio/ui";
import { cx } from "@/lib/cx";
import { thing } from "../model/thing";

export const Pass = () => <Button className={cx("x")}><Dialog />{thing}</Button>;
