FROM docker.io/library/python:3.12-slim@sha256:df5f432ededef71dda688441d1e57f631b2427541ac6cce5cf65da41745d3f76
WORKDIR /check
COPY requirements.txt ./
RUN pip install --no-cache-dir --root-user-action=ignore --require-hashes --only-binary :all: -r requirements.txt
COPY check.py ./
CMD ["python", "check.py"]
