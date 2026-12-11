# Run by scripts/up.sh through `ak shell`. Applies blueprints/frict-demo.yaml (retrying while the
# worker is still discovering the default blueprints it depends on) and sets what blueprints can't.
import sys
import time

from authentik.blueprints.models import BlueprintInstance
from authentik.blueprints.v1.importer import Importer
from authentik.core.apps import AppAccessWithoutBindings

PATH = "frict-demo/frict-demo.yaml"
deadline = time.monotonic() + 300
while True:
    importer = Importer.from_string(BlueprintInstance(path=PATH).retrieve())
    valid, logs = importer.validate()
    if valid and importer.apply():
        print(f"applied {PATH}")
        break
    if time.monotonic() > deadline:
        for log in logs:
            print(f"{log.logger}: {log.event}: {log.attributes}", file=sys.stderr)
        sys.exit(f"{PATH} did not apply within 300 s")
    time.sleep(5)

AppAccessWithoutBindings.set(False)
print("core_default_app_access:", AppAccessWithoutBindings.get())
if AppAccessWithoutBindings.get() is not False:
    sys.exit("could not turn off application access without bindings")
