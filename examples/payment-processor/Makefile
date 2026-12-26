SDK = ../../sdk/python

.PHONY: test

test:
	$(MAKE) -C $(SDK) install
	$(SDK)/venv/bin/python -m pytest
