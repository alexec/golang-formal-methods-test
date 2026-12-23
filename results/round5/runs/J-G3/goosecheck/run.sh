for m in $@; do echo "== $m"; timeout 400 lake build Kit.Proof.$m 2>&1 | grep -v '^warning\|Hint\|Note' | sed -n '/Kit.Proof/,$p' | grep -v ^trace| cut -c1-900|head -70; done
