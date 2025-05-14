#!/bin/bash
path=$(dirname $0)
source $path/.env && python3.11 $path/src/main.py

