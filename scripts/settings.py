# Run by scripts/up.sh through `ak shell`. Applies blueprints/frict-demo.yaml once the worker's
# discovery has applied the default blueprints it builds on, and sets what blueprints can't.
# Discovery applies a default whose file changed (fresh install, Authentik upgrade) on its own,
# which would undo what ours overrides (the sign-in title) if it ran after ours.
import sys
import time

from authentik.blueprints.models import BlueprintInstance
from authentik.blueprints.v1.hash import blueprint_hash
from authentik.blueprints.v1.importer import Importer
from authentik.core.apps import AppAccessWithoutBindings

PATH = "frict-demo/frict-demo.yaml"


def pending_defaults(importer):
    """Paths of the blueprints ours meta-applies that discovery hasn't applied at their current file."""
    pending = []
    for entry in importer.blueprint.entries:
        if entry.model != "authentik_blueprints.metaapplyblueprint":
            continue
        path = entry.attrs["identifiers"]["path"]
        instance = BlueprintInstance.objects.filter(path=path).first()
        if not instance or instance.last_applied_hash != blueprint_hash(instance.retrieve()):
            pending.append(path)
    return pending


deadline = time.monotonic() + 300
while True:
    importer = Importer.from_string(BlueprintInstance(path=PATH).retrieve())
    valid, logs = importer.validate()
    pending = pending_defaults(importer)
    if valid and not pending and importer.apply():
        print(f"applied {PATH}")
        break
    if time.monotonic() > deadline:
        for log in logs:
            print(f"{log.logger}: {log.event}: {log.attributes}", file=sys.stderr)
        sys.exit(f"{PATH} did not apply within 300 s; not yet applied by discovery: {pending}")
    time.sleep(5)

AppAccessWithoutBindings.set(False)
print("core_default_app_access:", AppAccessWithoutBindings.get())
if AppAccessWithoutBindings.get() is not False:
    sys.exit("could not turn off application access without bindings")
