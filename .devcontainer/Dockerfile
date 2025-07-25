FROM python:3.11-slim

# Optional system dependencies
RUN apt-get update && apt-get install -y \
    build-essential git curl openssh-client docker.io bash-completion && \
    rm -rf /var/lib/apt/lists/*

# Set working directory
WORKDIR /workspace

# Install pip requirements if needed (optional)
# COPY requirements.txt .
# RUN pip install -r requirements.txt

# The actual Python dependencies will be installed in 