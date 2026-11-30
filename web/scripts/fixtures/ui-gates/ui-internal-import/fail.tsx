// @ts-nocheck
/* eslint-disable */
// Fixture for scripts/ui-gates.test.ts. Never compiled into the app.

import { Button } from "@/ui/button/Button";
import { cx } from "../../ui/cx";
import { everything } from "@/ui";
import { deep } from "@lumilio/ui/button";

export const Fail = () => <Button className={cx("x")}>{everything}{deep}</Button>;
