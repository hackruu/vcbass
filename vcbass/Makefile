# VC Bass EQ — LADSPA plugin build (SPEC-VCBASS)

CC       ?= gcc
CROSS_CC ?= aarch64-linux-gnu-gcc

CFLAGS  := -O2 -fPIC -shared -Wall -Wextra -std=c11 $(EXTRA_CFLAGS)
LDLIBS  := -lm

PY      := /usr/bin/python3

BUILD   := build
OBJS    := vcbass.c ladspa.h

.PHONY: native cross test clean

native: $(BUILD)/vcbass.so

cross: $(BUILD)/vcbass-aarch64.so

$(BUILD):
	mkdir -p $(BUILD)

$(BUILD)/vcbass.so: $(OBJS) | $(BUILD)
	$(CC) $(CFLAGS) -o $@ vcbass.c $(LDLIBS)

$(BUILD)/vcbass-aarch64.so: $(OBJS) | $(BUILD)
	$(CROSS_CC) $(CFLAGS) -o $@ vcbass.c $(LDLIBS)

test: native
	$(PY) -m pytest -q tests/

clean:
	rm -rf $(BUILD)
