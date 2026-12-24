"use client";

import { useMemo, useState } from "react";

import { AppDialog } from "@/components/dialogs/app-dialog";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
import { DialogFooter } from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import {
  moveOptions,
  placeInput,
  type Place,
} from "@/features/departments/lib/tree";
import type { DepartmentTree, TreeTeam } from "@/features/departments/types";
import { useMoveTeam } from "@/features/teams/hooks/use-teams";
import { useLocale } from "@/providers/locale-provider";

export type MoveTeamTarget = {
  team: TreeTeam;
  /** Preselected place (a drop in the tree). */
  place?: Place;
};

function MoveTeamForm({
  tree,
  target,
  onClose,
}: {
  tree: DepartmentTree;
  target: MoveTeamTarget;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const move = useMoveTeam();
  const [picked, setPicked] = useState<string>(target.place ?? "");
  const places = useMemo(
    () => moveOptions(tree, target.team),
    [tree, target.team],
  );
  const selected = places.find((option) => option.place === picked);
  const options = places.map((option) => ({
    value: option.place,
    label: option.path.join(" / ") || t("departments.tree.no_department"),
  }));
  return (
    <div className="space-y-4">
      <div className="space-y-2">
        <Label htmlFor="move-team-place">
          {t("departments.tree.move_target")}
        </Label>
        <AsyncCombobox
          id="move-team-place"
          value={picked}
          onValueChange={setPicked}
          options={options}
          placeholder={t("departments.tree.move_placeholder")}
          searchPlaceholder={t("departments.tree.move_search")}
          emptyText={t("departments.tree.move_empty")}
        />
      </div>
      {selected && selected.departmentUuid !== target.team.department_uuid ? (
        <p className="text-muted-foreground text-sm">
          {t("departments.tree.move_department_changes")}
        </p>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t("form.cancel")}
        </Button>
        <Button
          type="button"
          disabled={!selected || move.isPending}
          onClick={() => {
            if (!selected) return;
            move.mutate(
              { uuid: target.team.uuid, place: placeInput(selected.place) },
              { onSuccess: onClose },
            );
          }}
        >
          {t("departments.tree.move")}
        </Button>
      </DialogFooter>
    </div>
  );
}

/** Moves a team with its sub-teams; the only way the tree moves a team. */
export function MoveTeamDialog({
  tree,
  target,
  onClose,
}: {
  tree: DepartmentTree;
  target: MoveTeamTarget | null;
  onClose: () => void;
}) {
  const { t } = useLocale();
  return (
    <AppDialog
      open={Boolean(target)}
      onOpenChange={(open) => !open && onClose()}
      title={t("departments.tree.move_title", {
        name: target?.team.name ?? "",
      })}
      description={t("departments.tree.move_description")}
    >
      {target ? (
        <MoveTeamForm tree={tree} target={target} onClose={onClose} />
      ) : null}
    </AppDialog>
  );
}
