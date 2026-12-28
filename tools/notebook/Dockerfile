# The notebook job: JupyterLab with the usual data libraries, used offline.
FROM python:3.12-slim
RUN pip install --no-cache-dir jupyterlab numpy pandas matplotlib
ENV HOME=/tmp MPLCONFIGDIR=/tmp/mpl
